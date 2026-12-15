package main

import (
	"embed"
	"fmt"
	"log"
	"os"

	"github.com/Tensyd/palworld-server-panel/internal/panel"
)

//go:embed static templates/index.html deploy
var assets embed.FS

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("Palworld Server Panel 4.0.0")
		return
	}
	if err := panel.New(assets).Run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}
