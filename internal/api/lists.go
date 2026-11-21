package api

import (
	"encoding/json"
	"io"
	"net/http"
)

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return false
	}
	return true
}

func (s *Server) setFavorite(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		if err := s.Store.SetFavorite(r.Context(), userID(r), id, on); err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"favorite": on})
	}
}

func (s *Server) lists(w http.ResponseWriter, r *http.Request) {
	lists, err := s.Store.Lists(r.Context(), userID(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lists": lists})
}

type listInput struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Query       *string `json:"query"` // smart lists: saved library filters
}

func (s *Server) createList(w http.ResponseWriter, r *http.Request) {
	var in listInput
	if !decode(w, r, &in) {
		return
	}
	name, desc, query := "", "", ""
	if in.Query != nil {
		query = *in.Query
	}
	if in.Name != nil {
		name = *in.Name
	}
	if in.Description != nil {
		desc = *in.Description
	}
	l, err := s.Store.CreateList(r.Context(), userID(r), name, desc, query)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, l)
}

func (s *Server) getList(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	l, err := s.Store.GetList(r.Context(), userID(r), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) updateList(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	var in listInput
	if !decode(w, r, &in) {
		return
	}
	l, err := s.Store.UpdateList(r.Context(), userID(r), id, in.Name, in.Description, in.Query)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) deleteList(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	if err := s.Store.DeleteList(r.Context(), userID(r), id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) addToList(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	var in struct {
		BookID int64 `json:"bookId"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := s.Store.AddToList(r.Context(), userID(r), id, in.BookID); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) removeFromList(w http.ResponseWriter, r *http.Request) {
	id, ok1 := pathID(r, "id")
	bookID, ok2 := pathID(r, "bookId")
	if !ok1 || !ok2 {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	if err := s.Store.RemoveFromList(r.Context(), userID(r), id, bookID); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) moveInList(w http.ResponseWriter, r *http.Request) {
	id, ok1 := pathID(r, "id")
	bookID, ok2 := pathID(r, "bookId")
	if !ok1 || !ok2 {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	var in struct {
		Position int `json:"position"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := s.Store.MoveInList(r.Context(), userID(r), id, bookID, in.Position); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
