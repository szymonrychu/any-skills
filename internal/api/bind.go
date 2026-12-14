package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// CheckBind refuses a listen address reachable beyond the host unless
// authentication is configured or insecure is set: without auth every client
// would act as the local principal.
func CheckBind(listen string, authConfigured, insecure bool) error {
	if authConfigured || insecure {
		return nil
	}
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("server.listen %q: %w", listen, err)
	}
	if config.Loopback(host) {
		return nil
	}
	return fmt.Errorf("server.listen %q is not a loopback address and authentication is not configured: pass --insecure to serve everyone as the local principal", listen)
}

// badRequest is a 400 whose text is shown to the caller.
type badRequest struct{ msg string }

func (e badRequest) Error() string        { return e.msg }
func (e badRequest) Is(target error) bool { return target == skills.ErrInvalid }

// decode reads the JSON body into v, refusing unknown fields. An empty body
// leaves v as it is.
func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return err
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		return badRequest{"invalid JSON body: " + err.Error()}
	}
	return nil
}

// intQuery reads a non-negative integer query parameter; absent is 0.
func intQuery(r *http.Request, key string) (int, error) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, badRequest{key + " must be a non-negative number"}
	}
	return n, nil
}

// boolQuery reads a flag: 1 or true.
func boolQuery(r *http.Request, key string) (bool, error) {
	switch r.URL.Query().Get(key) {
	case "", "0", "false":
		return false, nil
	case "1", "true":
		return true, nil
	}
	return false, badRequest{key + " must be 1, true, 0 or false"}
}

// idPath reads the numeric path value key.
func idPath(r *http.Request, key string) (int64, error) {
	n, err := strconv.ParseInt(r.PathValue(key), 10, 64)
	if err != nil || n <= 0 {
		return 0, badRequest{"bad " + key}
	}
	return n, nil
}
