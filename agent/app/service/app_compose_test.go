package service

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"gorm.io/gorm"
)

const composeTestTemplate = "services:\n  demo:\n    image: demo:latest\n    network_mode: host\n"

func composeTestDetail(t *testing.T, resource, source string) (*gorm.DB, model.App, model.AppDetail) {
	t.Helper()
	db := appCacheTestDB(t)
	app := model.App{Key: "demo", Name: "Demo", Resource: resource, Type: "website"}
	if err := db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	detail := model.AppDetail{AppId: app.ID, Version: "1.0", LastModified: 42, Params: `{"formFields":[]}`, DownloadUrl: source}
	if err := db.Create(&detail).Error; err != nil {
		t.Fatal(err)
	}
	return db, app, detail
}

func TestComposeOnDemandLocalAndCustomUseTheirDirectories(t *testing.T) {
	for _, resource := range []string{constant.AppResourceLocal, constant.AppResourceCustom} {
		t.Run(resource, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
			t.Cleanup(server.Close)
			_, app, detail := composeTestDetail(t, resource, server.URL+"/must-not-fetch.tar.gz")
			appCacheTestWrite(t, filepath.Join(app.GetAppResourcePath(), detail.Version, "docker-compose.yml"), composeTestTemplate)
			if err := ensureAppDetailCompose(app, &detail); err != nil {
				t.Fatal(err)
			}
			if detail.DockerCompose != composeTestTemplate || calls.Load() != 0 {
				t.Fatalf("local resource used remote template: %+v, calls=%d", detail, calls.Load())
			}
		})
	}
}

func TestRemoteComposeFetchIsDisabled(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	db, app, detail := composeTestDetail(t, constant.AppResourceRemote, server.URL+"/demo.tar.gz")
	if err := ensureAppDetailCompose(app, &detail); err == nil {
		t.Fatal("remote Compose fetch was accepted")
	}
	var stored model.AppDetail
	if err := db.First(&stored, detail.ID).Error; err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 0 || stored.DockerCompose != "" {
		t.Fatalf("disabled remote source was contacted or cached: calls=%d detail=%+v", calls.Load(), stored)
	}
}

func TestComposeCacheRejectsConcurrentMetadataUpdates(t *testing.T) {
	for _, field := range []string{"last_modified", "params", "download_url"} {
		t.Run(field, func(t *testing.T) {
			db, _, detail := composeTestDetail(t, constant.AppResourceRemote, "https://example.com/demo.tar.gz")
			value := interface{}("new value")
			if field == "last_modified" {
				value = 43
			}
			if err := db.Model(&model.AppDetail{}).Where("id = ?", detail.ID).Updates(map[string]interface{}{field: value, "docker_compose": "new template"}).Error; err != nil {
				t.Fatal(err)
			}
			if err := cacheAppDetailCompose(&detail, []byte(composeTestTemplate)); err == nil {
				t.Fatal("stale template overwrote newer metadata")
			}
			var stored model.AppDetail
			if err := db.First(&stored, detail.ID).Error; err != nil {
				t.Fatal(err)
			}
			if stored.DockerCompose != "new template" || detail.DockerCompose != "" {
				t.Fatalf("stale cache result was retained: %+v", stored)
			}
		})
	}
}

func TestComposeCachePropagatesWriteFailure(t *testing.T) {
	db, _, detail := composeTestDetail(t, constant.AppResourceRemote, "https://example.com/demo.tar.gz")
	if err := db.Exec("CREATE TRIGGER reject_compose BEFORE UPDATE OF docker_compose ON app_details BEGIN SELECT RAISE(FAIL, 'test write failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	if err := cacheAppDetailCompose(&detail, []byte(composeTestTemplate)); err == nil || detail.DockerCompose != "" {
		t.Fatal("failed cache write was ignored")
	}
}

func TestRuntimeDetailRejectsRemoteSourceWithoutRequest(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	db, app, detail := composeTestDetail(t, constant.AppResourceRemote, server.URL+"/demo.tar.gz")
	app.Type = constant.RuntimeNode
	if err := db.Model(&app).UpdateColumn("type", app.Type).Error; err != nil {
		t.Fatal(err)
	}
	appCacheTestWrite(t, filepath.Join(app.GetAppResourcePath(), detail.Version, "docker-compose.yml"), "services:\n  stale:\n    image: stale:old\n")
	res, err := (AppService{}).GetAppDetail(app.ID, detail.Version, "runtime")
	if err == nil || calls.Load() != 0 {
		t.Fatalf("remote runtime detail was not rejected before network access: %+v, %v, calls=%d", res, err, calls.Load())
	}
	var stored model.AppDetail
	if err := db.First(&stored, detail.ID).Error; err != nil || stored.DockerCompose != "" {
		t.Fatalf("remote template was cached: %+v, %v", stored, err)
	}
}
