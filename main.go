package main

import (
	"embed"
	"io/fs"
	"log"
	goruntime "runtime"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

// The frontend is plain static files (no build step) embedded into the binary.
//
//go:embed all:frontend
var assets embed.FS

func main() {
	frontend, err := fs.Sub(assets, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	app := NewApp()
	// Without an Edit menu, Cmd+C / Cmd+V / Cmd+A do not work in inputs on macOS.
	var appMenu *menu.Menu
	if goruntime.GOOS == "darwin" {
		appMenu = menu.NewMenu()
		appMenu.Append(menu.AppMenu())
		appMenu.Append(menu.EditMenu())
	}
	err = wails.Run(&options.App{
		Title:     "Object Storage Manager",
		Width:     1200,
		Height:    780,
		MinWidth:  860,
		MinHeight: 520,
		AssetServer: &assetserver.Options{
			Assets: frontend,
		},
		Menu:      appMenu,
		OnStartup: app.startup,
		Bind:      []interface{}{app},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: true,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
