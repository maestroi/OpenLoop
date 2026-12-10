package main

import (
	"fmt"
	"net/http"
	"net/url"
)

// uniqueNames makes project names unique for addressing by name: a repeat of "foo" becomes "foo-2", then "foo-3".
func uniqueNames(ps []project) []project {
	seen := map[string]int{}
	out := make([]project, len(ps))
	for i, p := range ps {
		seen[p.Name]++
		if n := seen[p.Name]; n > 1 {
			p.Name = fmt.Sprintf("%s-%d", p.Name, n)
		}
		out[i] = p
	}
	return out
}

func projectByName(ps []project, name string) (project, bool) {
	for _, p := range ps {
		if p.Name == name {
			return p, true
		}
	}
	return project{}, false
}

// redirectOldIndex sends an old `/?r=<index>` link to the project's page; false if the request carries no valid index.
func redirectOldIndex(w http.ResponseWriter, r *http.Request, ps []project) bool {
	i := -1
	if _, err := fmt.Sscan(r.URL.Query().Get("r"), &i); err != nil || i < 0 || i >= len(ps) {
		return false
	}
	http.Redirect(w, r, "/p/"+url.PathEscape(ps[i].Name)+"/overview", http.StatusFound)
	return true
}
