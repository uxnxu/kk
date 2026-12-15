package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/gin-gonic/gin"
)

func TestRemoteAppSourceIsDisabled(t *testing.T) {
	db := iconSyncDB(t)
	apps := []model.App{
		{Key: "remote-demo", Name: "Remote Demo", Type: "website", Resource: constant.AppResourceRemote},
		{Key: "local-demo", Name: "Local Demo", Type: "website", Resource: constant.AppResourceLocal},
		{Key: "custom-demo", Name: "Custom Demo", Type: "website", Resource: constant.AppResourceCustom},
	}
	if err := db.Create(&apps).Error; err != nil {
		t.Fatal(err)
	}
	detail := model.AppDetail{AppId: apps[0].ID, Version: "1.0", Params: "{}"}
	if err := db.Create(&detail).Error; err != nil {
		t.Fatal(err)
	}

	service := AppService{}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	page, err := service.PageApp(ctx, request.AppSearch{PageInfo: dto.PageInfo{Page: 1, PageSize: 10}})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("app catalog exposed remote apps: total=%d items=%+v", page.Total, page.Items)
	}
	for _, item := range page.Items {
		if item.Key == "remote-demo" {
			t.Fatal("remote app is visible in the catalog")
		}
	}

	tags := []model.Tag{{Key: "remote-only"}, {Key: "local-visible"}}
	if err := db.Create(&tags).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]model.AppTag{
		{AppId: apps[0].ID, TagId: tags[0].ID},
		{AppId: apps[1].ID, TagId: tags[1].ID},
	}).Error; err != nil {
		t.Fatal(err)
	}
	appTags, err := service.GetAppTags(ctx)
	if err != nil || len(appTags) != 1 || appTags[0].Key != "local-visible" {
		t.Fatalf("remote app tags were exposed: %+v, %v", appTags, err)
	}

	if _, err := service.PageApp(ctx, request.AppSearch{Resource: constant.AppResourceRemote}); err == nil {
		t.Fatal("explicit remote catalog query was accepted")
	}
	if _, err := service.GetApp(ctx, "remote-demo"); err == nil {
		t.Fatal("remote app details were exposed")
	}
	if _, err := service.GetAppDetail(apps[0].ID, detail.Version, ""); err == nil {
		t.Fatal("remote app detail was exposed")
	}
	if _, err := service.GetAppDetailByID(detail.ID); err == nil {
		t.Fatal("remote app detail ID was exposed")
	}
	if _, err := service.Install(request.AppInstallCreate{AppDetailId: detail.ID, Name: "remote-demo"}, false); err == nil {
		t.Fatal("remote app installation was accepted")
	}
	if _, err := service.GetAppUpdate(); err == nil {
		t.Fatal("remote app store update check was accepted")
	}
	if err := service.SyncAppListFromRemote(""); err == nil {
		t.Fatal("remote app store synchronization was accepted")
	}
}

func TestRemoteAppUpgradeIsDisabledAndInstalledComposeRemainsAvailable(t *testing.T) {
	db := iconSyncDB(t)
	app := model.App{Key: "remote-installed", Name: "Remote Installed", Type: "website", Resource: constant.AppResourceRemote}
	if err := db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	detail := model.AppDetail{AppId: app.ID, Version: "1.0", Params: "{}"}
	if err := db.Create(&detail).Error; err != nil {
		t.Fatal(err)
	}
	const compose = "services:\n  app:\n    image: vendor/app:1.0\n"
	install := model.AppInstall{
		Name: "remote-installed", AppId: app.ID, AppDetailId: detail.ID, Version: detail.Version,
		Env: "{}", DockerCompose: compose, Status: constant.StatusRunning,
		ContainerName: "remote-installed", ServiceName: "app",
	}
	if err := db.Create(&install).Error; err != nil {
		t.Fatal(err)
	}

	service := NewIAppInstalledService()
	if _, err := service.GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID}); err == nil {
		t.Fatal("remote app update versions were exposed")
	}
	if err := upgradeInstall(request.AppInstallUpgrade{InstallID: install.ID, DetailID: detail.ID}); err == nil {
		t.Fatal("remote app upgrade was accepted")
	}
	config, err := service.GetParams(install.ID)
	if err != nil || config.RawCompose != compose || !config.IsEdit {
		t.Fatalf("installed app config was not served from its saved Compose: %+v, %v", config, err)
	}
}

func TestRemoteAppIconDoesNotRedirectToExternalSource(t *testing.T) {
	db := iconSyncDB(t)
	app := model.App{Key: "remote-icon", Resource: constant.AppResourceRemote, Icon: "https://apps-assets.example/icon.png"}
	if err := db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	_, source, _, err := (AppService{}).GetAppIcon(app.Key)
	if err == nil || source != "" || !strings.Contains(err.Error(), "remote app catalog and downloads are disabled") {
		t.Fatalf("remote icon was not rejected: source=%q err=%v", source, err)
	}
	installed, err := handleInstalled([]model.AppInstall{{App: app, Status: constant.StatusRunning}}, false, false, false)
	if err != nil || len(installed) != 1 || installed[0].Icon != "" {
		t.Fatalf("installed remote app exposed an external icon: %+v, %v", installed, err)
	}
}
