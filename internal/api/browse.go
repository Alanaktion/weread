package api

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Alanaktion/weread/internal/store"
)

func facetParams(r *http.Request) store.FacetParams {
	q := r.URL.Query()
	return store.FacetParams{
		Query:  q.Get("q"),
		Letter: q.Get("letter"),
		Sort:   q.Get("sort"),
		Limit:  int(queryInt(r, "limit")),
		Offset: int(queryInt(r, "offset")),
	}
}

func (s *Server) facetList(list func(*http.Request, store.FacetParams) ([]store.Facet, int, error), key string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, total, err := list(r, facetParams(r))
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{key: items, "total": total})
	}
}

func (s *Server) facetGet(get func(*http.Request, int64) (*store.Facet, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		f, err := get(r, id)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, f)
	}
}

func (s *Server) browseRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/suggest", func(w http.ResponseWriter, r *http.Request) {
		sg, err := s.Store.Suggest(r.Context(), userID(r), r.URL.Query().Get("q"))
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, sg)
	})
	mux.HandleFunc("GET /api/authors", s.facetList(func(r *http.Request, p store.FacetParams) ([]store.Facet, int, error) {
		return s.Store.Authors(r.Context(), p)
	}, "authors"))
	mux.HandleFunc("GET /api/authors/{id}", s.facetGet(func(r *http.Request, id int64) (*store.Facet, error) {
		return s.Store.Author(r.Context(), id)
	}))
	mux.HandleFunc("GET /api/series", s.facetList(func(r *http.Request, p store.FacetParams) ([]store.Facet, int, error) {
		return s.Store.SeriesList(r.Context(), p)
	}, "series"))
	mux.HandleFunc("GET /api/series/{id}", s.facetGet(func(r *http.Request, id int64) (*store.Facet, error) {
		return s.Store.Series(r.Context(), id)
	}))
}

func (s *Server) tagRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tags", s.facetList(func(r *http.Request, p store.FacetParams) ([]store.Facet, int, error) {
		return s.Store.Tags(r.Context(), p)
	}, "tags"))
	mux.HandleFunc("GET /api/tags/{id}", s.facetGet(func(r *http.Request, id int64) (*store.Facet, error) {
		return s.Store.Tag(r.Context(), id)
	}))
	mux.HandleFunc("POST /api/books/{id}/tags", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		var in struct {
			Name string `json:"name"`
		}
		if !decode(w, r, &in) {
			return
		}
		t, err := s.Store.AddTag(r.Context(), userID(r), id, in.Name)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, t)
	})
	mux.HandleFunc("DELETE /api/books/{id}/tags/{tagId}", func(w http.ResponseWriter, r *http.Request) {
		id, ok1 := pathID(r, "id")
		tid, ok2 := pathID(r, "tagId")
		if !ok1 || !ok2 {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		if err := s.Store.RemoveTag(r.Context(), userID(r), id, tid); err != nil {
			s.fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/books/bulk", func(w http.ResponseWriter, r *http.Request) {
		var a store.BulkAction
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&a); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		n, err := s.Store.Bulk(r.Context(), userID(r), a)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"changed": n})
	})
}
