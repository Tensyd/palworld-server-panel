package main

import (
	"embed"
	"log"
	"os"

	"github.com/Tensyd/palworld-server-panel/internal/panel"
)

//go:embed static templates/index.html deploy
var assets embed.FS

func main() {
	if err := panel.New(assets).Run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}
