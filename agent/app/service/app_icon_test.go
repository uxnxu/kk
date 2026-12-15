package service

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/gin-gonic/gin"
	goi18n "github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
	"gorm.io/gorm"
)

func iconSyncDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := appCacheTestDB(t)
	if err := db.AutoMigrate(&model.Tag{}, &model.AppInstall{}, &model.AppInstallResource{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]model.Setting{{Key: "SystemVersion", Value: "2.4.0"}, {Key: "AppStoreSyncStatus", Value: constant.StatusSyncSuccess}}).Error; err != nil {
		t.Fatal(err)
	}
	oldI18n := global.I18n
	global.I18n = goi18n.NewLocalizer(goi18n.NewBundle(language.English), "en")
	t.Cleanup(func() { global.I18n = oldI18n })
	return db
}

func TestAppIconURLsReachListDetailAndInstalled(t *testing.T) {
	db := iconSyncDB(t)
	for _, icon := range []string{"https://cdn.example/icon.png?signature=a%2Bb", "app_legacy.png?etag=old", "bG9jYWw="} {
		app := model.App{Key: "demo-" + icon[:4], Name: "demo", Type: "website", Resource: constant.AppResourceCustom, Status: constant.AppNormal, Icon: icon}
		app.Name = app.Key
		if err := db.Create(&app).Error; err != nil {
			t.Fatal(err)
		}
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		got, err := (AppService{}).PageApp(ctx, request.AppSearch{PageInfo: dto.PageInfo{Page: 1, PageSize: 10}, Name: app.Key})
		if err != nil || len(got.Items) != 1 {
			t.Fatalf("list failed: %+v, %v", got, err)
		}
		want := ""
		if strings.HasPrefix(icon, "https:") {
			want = icon
		}
		if got.Items[0].Icon != want {
			t.Fatalf("list icon = %q, want %q", got.Items[0].Icon, want)
		}
		detail, err := (AppService{}).GetApp(ctx, app.Key)
		if err != nil || detail.Icon != icon {
			t.Fatalf("detail icon = %+v, %v", detail, err)
		}
		installed, err := handleInstalled([]model.AppInstall{{App: app, Status: constant.StatusRunning}}, false, false, false)
		if err != nil || len(installed) != 1 || installed[0].Icon != want {
			t.Fatalf("installed icon = %+v, %v", installed, err)
		}
	}
}

func TestLocalAppLogoKeepsBase64Delivery(t *testing.T) {
	db := iconSyncDB(t)
	dir := t.TempDir()
	const image = "\x89PNG\r\n\x1a\nlocal-icon"
	appCacheTestWrite(t, filepath.Join(dir, "data.yml"), "additionalProperties:\n  key: demo\n  name: Local Demo\n  type: website\n")
	appCacheTestWrite(t, filepath.Join(dir, "README.md"), "local application")
	appCacheTestWrite(t, filepath.Join(dir, "logo.png"), image)
	app, err := handleLocalApp(dir)
	if err != nil || app.Resource != constant.AppResourceLocal || app.Icon != base64.StdEncoding.EncodeToString([]byte(image)) {
		t.Fatalf("local logo parsing changed: %+v, %v", app, err)
	}
	if err := db.Create(app).Error; err != nil {
		t.Fatal(err)
	}
	data, source, etag, err := (AppService{}).GetAppIcon(app.Key)
	if err != nil || string(data) != image || source != "" || etag != "" {
		t.Fatalf("local logo no longer uses historical delivery: %q, %q, %q, %v", data, source, etag, err)
	}
}
