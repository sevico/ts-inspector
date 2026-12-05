package main

import (
	"embed"
	"log"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := &App{}
	if len(os.Args) == 2 {
		app.initialPath = os.Args[1]
	}
	err := wails.Run(&options.App{
		Title: "TS Inspector", Width: 1200, Height: 860, MinWidth: 760, MinHeight: 580,
		BackgroundColour: options.NewRGB(16, 25, 35),
		AssetServer:      &assetserver.Options{Assets: assets},
		DragAndDrop:      &options.DragAndDrop{EnableFileDrop: true},
		OnStartup:        app.startup, OnShutdown: app.shutdown,
		ErrorFormatter: formatAppError,
		Bind:           []interface{}{app},
	})
	if err != nil {
		log.Fatal(err)
	}
}
