package service

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/subosito/gotenv"
	"gopkg.in/yaml.v3"
)

func ensureAppDetailCompose(app model.App, detail *model.AppDetail) error {
	if strings.TrimSpace(detail.DockerCompose) != "" && validateAppDetailCompose([]byte(detail.DockerCompose)) == nil {
		return nil
	}
	var content []byte
	var err error
	if app.IsLocalApp() || app.IsCustomApp() {
		content, err = os.ReadFile(filepath.Join(app.GetAppResourcePath(), detail.Version, "docker-compose.yml"))
	} else {
		return errRemoteAppSourceDisabled
	}
	if err != nil {
		return buserr.WithDetail("ErrGetCompose", err.Error(), err)
	}
	return cacheAppDetailCompose(detail, content)
}

func validateAppDetailCompose(content []byte) error {
	var compose struct {
		Services map[string]map[string]interface{} `yaml:"services"`
	}
	if err := yaml.Unmarshal(content, &compose); err != nil {
		return buserr.WithDetail("ErrGetCompose", err.Error(), err)
	}
	if len(compose.Services) == 0 {
		return buserr.WithDetail("ErrGetCompose", "docker-compose.yml has no services", nil)
	}
	for name, service := range compose.Services {
		if strings.TrimSpace(name) == "" || len(service) == 0 {
			return buserr.WithDetail("ErrGetCompose", "docker-compose.yml has an empty service", nil)
		}
	}
	return nil
}

func cacheAppDetailCompose(detail *model.AppDetail, content []byte) error {
	if err := validateAppDetailCompose(content); err != nil {
		return err
	}
	stored, err := appDetailRepo.CacheCompose(*detail, string(content))
	if err != nil {
		return buserr.WithDetail("ErrGetCompose", err.Error(), err)
	}
	if !stored {
		return buserr.WithDetail("ErrGetCompose", "application resources changed; retry the operation", nil)
	}
	detail.DockerCompose = string(content)
	return nil
}

func LoadAppPackageEnvironment(app model.App, detail model.AppDetail) (map[string]string, error) {
	if err := downloadApp(app, detail, nil, nil); err != nil {
		return nil, err
	}
	values, err := gotenv.Read(filepath.Join(app.GetAppResourcePath(), detail.Version, ".env"))
	if os.IsNotExist(err) {
		return make(map[string]string), nil
	}
	return values, err
}
