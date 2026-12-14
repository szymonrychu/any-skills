package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"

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

// cop refuses cross-origin writes (Sec-Fetch-Site, else Origin against Host);
// requests with neither header, such as the client's or curl's, pass.
var cop = http.NewCrossOriginProtection()

var errCrossOrigin = fmt.Errorf("%w: cross-origin request", skills.ErrForbidden)

// unsupportedMedia is a 415.
type unsupportedMedia struct{}

func (unsupportedMedia) Error() string { return "send the body as application/json" }

// validator is an input that checks itself.
type validator interface{ Validate() error }

// decode reads the one JSON value of the body into v and checks it with its
// Validate. The body is required, must be application/json (an optional
// charset of utf-8), unknown fields and anything after the value are refused.
func decode(r *http.Request, v any) error { return decodeBody(r, v, true, true) }

// decodeOptional is decode for a body that may be empty (then v stays as it is
// and is not validated).
func decodeOptional(r *http.Request, v any) error { return decodeBody(r, v, false, true) }

// decodeNoCheck is decode without the Validate of v, for a body the handler completes first.
func decodeNoCheck(r *http.Request, v any) error {
	return decodeBody(r, v, true, false)
}

func decodeBody(r *http.Request, v any, required, check bool) error {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		if required {
			return badRequest{"the request needs a JSON body"}
		}
		return nil
	}
	mt, params, merr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if merr != nil || mt != "application/json" || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
		return unsupportedMedia{}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return badRequest{"invalid JSON body: " + err.Error()}
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return badRequest{"invalid JSON body: unexpected data after the JSON value"}
	}
	if vv, ok := v.(validator); ok && check {
		return vv.Validate()
	}
	return nil
}

// notNegative refuses a negative number in a JSON body.
func notNegative(what string, n int) error {
	if n < 0 {
		return badRequest{what + " cannot be negative"}
	}
	return nil
}

// validFile refuses a file path the rules of C5 forbid.
func validFile(p string) error {
	if !skills.ValidFilePath(p) {
		return badRequest{"not a valid file path"}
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
