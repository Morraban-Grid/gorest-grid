package httpapi

import (
	"encoding/json/v2"
	"errors"
	"mime"
	"net/http"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
)

// NFR-08: request bodies are limited to 16 KiB.
const maxBodyBytes = 16 << 10

// decodeJSON reads exactly one JSON object into out. Unknown, duplicated and
// differently cased members are rejected. It writes the problem itself and
// returns false on failure.
func decodeJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeProblem(w, r, codeUnsupportedMediaType, "Content-Type must be application/json")
		return false
	}
	err = json.UnmarshalRead(http.MaxBytesReader(w, r.Body, maxBodyBytes), out, json.RejectUnknownMembers(true))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeProblem(w, r, codePayloadTooLarge, "the body exceeds 16 KiB")
	case err != nil:
		writeProblem(w, r, domain.CodeInvalidRequest, "the body is not a valid JSON object for this operation")
	default:
		return true
	}
	return false
}
