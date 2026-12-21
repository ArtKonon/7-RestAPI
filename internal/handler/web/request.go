package web

import (
	"errors"
	"net/http"
	"strconv"
)

// maxFormBytes is the largest form the pages accept; the JSON API has the same limit.
// net/http itself reads up to 10 MB of a form into memory.
const maxFormBytes = 1 << 20

// parseForm reads the submitted form. When it cannot, it writes the answer and returns
// false.
func parseForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	err := r.ParseForm()
	if err == nil {
		return true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "The form is too large. Shorten the text and send it again.", http.StatusRequestEntityTooLarge)
		return false
	}
	http.Error(w, "invalid form data", http.StatusBadRequest)
	return false
}

// pathID reads the {id} path value, which app.registerWebRoutes copies from gin.
func pathID(r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	return id, err == nil && id > 0
}

// invalidValueMessage is the form error for a value that only the database rejected.
const invalidValueMessage = "One of the values is too long or has characters that cannot be stored."
