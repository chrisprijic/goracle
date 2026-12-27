// Package web serves a to-do list.
package web

import (
	"embed"
	"html/template"
	"net/http"
	"strconv"
)

//go:embed templates
var files embed.FS

var pages = template.Must(template.ParseFS(files, "templates/*.gohtml"))

type Item struct {
	ID   int
	Name string
	Done bool
}

type Server struct{ Items []Item }

// Toggle flips one item. An HTMX request gets the item's row and the count of
// items left, and any other request gets a redirect to the page.
func (s *Server) Toggle(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 0 || id >= len(s.Items) {
		http.Error(w, "no such item", http.StatusNotFound)
		return
	}
	s.Items[id].Done = !s.Items[id].Done
	if r.Header.Get("HX-Request") != "true" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	pages.ExecuteTemplate(w, "row", s.Items[id])
	pages.ExecuteTemplate(w, "count", s.left())
}

func (s *Server) left() int {
	n := 0
	for _, it := range s.Items {
		if !it.Done {
			n++
		}
	}
	return n
}
