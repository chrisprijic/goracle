// Package tags serves the tags of an article.
package tags

import (
	"encoding/json"
	"net/http"
	"strings"
)

// Store holds the tags of each article.
type Store struct{ Articles map[string][]string }

// Search answers GET /articles/{id}/tags?q=text with the article's tags that
// contain text, as {"tags": [...]}.
func (s *Store) Search(w http.ResponseWriter, r *http.Request) {
	all, ok := s.Articles[r.PathValue("id")]
	if !ok {
		http.Error(w, "no such article", http.StatusNotFound)
		return
	}
	var found []string
	for _, tag := range all {
		if strings.Contains(tag, r.URL.Query().Get("q")) {
			found = append(found, tag)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"tags": found})
}
