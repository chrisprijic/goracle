// Command compileskills writes goracle's agent skills, compiled from
// upstream's, into the module. Run it with go generate ./skills.
package main

import (
	"context"
	"log"
	"os"
	"path/filepath"

	"github.com/chrisprijic/goracle/internal/upstream"
)

func main() {
	log.SetFlags(0)
	passages, err := os.ReadFile("passages.txt")
	if err != nil {
		log.Fatal(err)
	}
	checkout, err := upstream.Checkout(context.Background(), upstream.Commit)
	if err != nil {
		log.Fatal(err)
	}
	files, err := upstream.CompileSkills(checkout, string(passages))
	if err != nil {
		log.Fatal(err)
	}
	for path, text := range files {
		path = filepath.Join("..", filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
