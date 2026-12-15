package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/glebarez/sqlite"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func appCacheTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "cache.db")), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.App{}, &model.AppDetail{}, &model.AppTag{}, &model.Setting{}); err != nil {
		t.Fatal(err)
	}
	oldDB, oldDir, oldLog := global.DB, global.Dir, global.LOG
	global.DB = db
	global.Dir = global.SystemDir{AppResourceDir: t.TempDir()}
	global.Dir.RemoteAppResourceDir = filepath.Join(global.Dir.AppResourceDir, constant.AppResourceRemote)
	global.Dir.LocalAppResourceDir = filepath.Join(global.Dir.AppResourceDir, constant.AppResourceLocal)
	global.Dir.CustomAppResourceDir = filepath.Join(global.Dir.AppResourceDir, constant.AppResourceCustom)
	global.LOG = logrus.New()
	global.LOG.SetOutput(io.Discard)
	t.Cleanup(func() {
		global.DB, global.Dir, global.LOG = oldDB, oldDir, oldLog
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := db.Create(&model.Setting{Key: "AppStoreLastModified", Value: "42"}).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func appCacheTestWrite(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadAppRejectsRemoteSourceWithoutRequest(t *testing.T) {
	appCacheTestDB(t)
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	app := model.App{Key: "demo", Name: "Demo", Resource: constant.AppResourceRemote}
	detail := model.AppDetail{Version: "1.0", DownloadUrl: server.URL + "/demo.tar.gz"}
	install := &model.AppInstall{}
	if err := downloadApp(app, detail, install, nil); err == nil {
		t.Fatal("remote package download was accepted")
	}
	if calls != 0 {
		t.Fatalf("remote package source was contacted %d times", calls)
	}
	if install.Status != constant.StatusDownloadErr || install.Message == "" {
		t.Fatalf("rejected package request was not reported: %+v", install)
	}
}

func TestGetPHPAppDetailUsesLocalAndCustomMetadata(t *testing.T) {
	const oldYAML = "additionalProperties:\n  formFields:\n    - envKey: PHP_VERSION\n      type: select\n      default: 8.1.34\n"
	const compose = "services:\n  php:\n    image: php:test\n"
	for _, resource := range []string{constant.AppResourceLocal, constant.AppResourceCustom} {
		t.Run(resource, func(t *testing.T) {
			db := appCacheTestDB(t)
			app := model.App{Key: "php", Name: "PHP", Type: constant.RuntimePHP, Resource: resource}
			if err := db.Create(&app).Error; err != nil {
				t.Fatal(err)
			}
			versionDir := filepath.Join(app.GetAppResourcePath(), "8")
			appCacheTestWrite(t, filepath.Join(versionDir, "data.yml"), oldYAML)
			appCacheTestWrite(t, filepath.Join(versionDir, "docker-compose.yml"), compose)
			detail := model.AppDetail{AppId: app.ID, Version: "8", Params: `{"formFields":[]}`}
			if err := db.Create(&detail).Error; err != nil {
				t.Fatal(err)
			}

			got, err := (AppService{}).GetAppDetail(app.ID, "8", "runtime")
			if err != nil {
				t.Fatal(err)
			}
			formFields, ok := got.Params.(map[string]interface{})["formFields"].([]interface{})
			if !ok || len(formFields) != 1 {
				t.Fatalf("local runtime form data missing: %+v", got.Params)
			}
			formField, ok := formFields[0].(map[string]interface{})
			if !ok || formField["default"] != "8.1.34" || got.Image != "php" {
				t.Fatalf("unexpected local runtime form data: %+v", got)
			}
		})
	}
}
