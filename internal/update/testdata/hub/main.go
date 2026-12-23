// Hub stands in for GitHub in the Windows test: it offers one release from a folder.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
)

func main() {
	addr, dir, v := os.Args[1], os.Args[2], os.Args[3]
	name := "ZZZ-Mod-Configurator-" + v + ".zip"
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		log.Fatal(err)
	}
	notes, _ := os.ReadFile(filepath.Join(dir, "notes.md"))
	http.HandleFunc("/releases", func(w http.ResponseWriter, _ *http.Request) {
		file := map[string]any{"name": name, "size": len(b), "digest": fmt.Sprintf("sha256:%x", sha256.Sum256(b)), "browser_download_url": "http://" + addr + "/file"}
		json.NewEncoder(w).Encode([]any{map[string]any{"tag_name": "v" + v, "body": string(notes), "published_at": "2026-01-01T00:00:00Z", "assets": []any{file}}})
	})
	http.HandleFunc("/file", func(w http.ResponseWriter, _ *http.Request) { w.Write(b) })
	log.Fatal(http.ListenAndServe(addr, nil))
}
