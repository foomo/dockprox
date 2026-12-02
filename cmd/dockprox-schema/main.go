package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/foomo/dockprox/pkg/config"
)

func main() {
	out := flag.String("out", "dockprox.schema.json", "output path")

	flag.Parse()

	buf, err := json.MarshalIndent(config.Schema(), "", "  ")
	if err != nil {
		log.Fatalf("marshal: %v", err)
	}

	if err := os.WriteFile(*out, append(buf, '\n'), 0o644); err != nil { //nolint:gosec
		log.Fatalf("write: %v", err)
	}
}
