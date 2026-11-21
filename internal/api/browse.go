package api

import (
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
