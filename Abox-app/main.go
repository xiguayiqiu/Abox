package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func init() {
	application.RegisterEvent[TerminalData]("terminal:data")
	application.RegisterEvent[TerminalExit]("terminal:exit")
	application.RegisterEvent[InstallLog]("install:log")
	application.RegisterEvent[CloudProgress]("cloud:progress")
	application.RegisterEvent[UpdateLog]("update:log")
}

var app *application.App

func main() {
	store := &settingsStore{resolve: settingsFile}
	r := &runner{settings: store}

	abox := &AboxService{r: r}
	terminal := &TerminalService{r: r}
	settings := &SettingsService{r: r}
	install := &InstallService{r: r}
	cloud := &CloudService{r: r}
	profiles := &ProfileService{r: r}
	updates := &UpdateService{r: r}

	app = application.New(application.Options{
		Name:        "Abox",
		Description: "Abox 容器管理",
		Services: []application.Service{
			application.NewService(abox),
			application.NewService(terminal),
			application.NewService(settings),
			application.NewService(install),
			application.NewService(cloud),
			application.NewService(profiles),
			application.NewService(updates),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})
	terminal.app = app
	install.app = app
	cloud.app = app
	updates.app = app

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Abox",
		Width:            420,
		Height:           860,
		BackgroundColour: application.NewRGB(25, 28, 32),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
