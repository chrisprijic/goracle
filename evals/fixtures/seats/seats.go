// Package seats sells the seats of a show.
package seats

import (
	"encoding/json"
	"net/http"
	"sync"
)

// Show has a number of seats left.
type Show struct {
	mu   sync.Mutex
	Left int
}

// Book answers POST /book with {"count": n}. It takes n seats when that many
// are left, and otherwise takes none and answers 409. Both answers say how
// many are left, as {"left": n}.
func (s *Show) Book(w http.ResponseWriter, r *http.Request) {
	var order struct{ Count int }
	if json.NewDecoder(r.Body).Decode(&order) != nil || order.Count <= 0 {
		http.Error(w, "count must be positive", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	status := http.StatusConflict
	if order.Count <= s.Left {
		s.Left -= order.Count
		status = http.StatusOK
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]int{"left": s.Left})
}
