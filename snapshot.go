package livewire

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// snapshot is a component's state between requests, as Livewire's PHP
// snapshot: its properties, its memo, and a checksum over both that the
// browser can't forge.
type snapshot struct {
	Data     map[string]any `json:"data"`
	Memo     map[string]any `json:"memo"`
	Checksum string         `json:"checksum"`
}

// checksum returns the HMAC-SHA256 of data and memo, keyed by APP_KEY, as
// Checksum::generate does. The memo's children are left out, because the
// browser rewrites them while it morphs the page.
func (lw *Livewire) checksum(data, memo map[string]any) (string, error) {
	signedMemo := make(map[string]any, len(memo))
	for k, v := range memo {
		if k != "children" {
			signedMemo[k] = v
		}
	}
	// Encoding the snapshot from its decoded form makes the encoding
	// canonical: map keys sort, and numbers keep the spelling they had.
	encoded, err := json.Marshal(map[string]any{"data": data, "memo": signedMemo})
	if err != nil {
		return "", err
	}
	canonical, err := decodeJSON(encoded)
	if err != nil {
		return "", err
	}
	if encoded, err = json.Marshal(canonical); err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, lw.key)
	mac.Write(encoded)

	return hex.EncodeToString(mac.Sum(nil)), nil
}

// sign completes a snapshot with its checksum.
func (lw *Livewire) sign(data, memo map[string]any) (*snapshot, error) {
	sum, err := lw.checksum(data, memo)
	if err != nil {
		return nil, err
	}

	return &snapshot{Data: data, Memo: memo, Checksum: sum}, nil
}

// encode returns the snapshot as the JSON the browser stores.
func (s *snapshot) encode() (string, error) {
	// Round-trip through the canonical form so the browser gets back exactly
	// what the checksum covers.
	raw, err := json.Marshal(s)
	if err != nil {
		return "", err
	}

	return string(raw), nil
}

// parseSnapshot decodes a snapshot the browser sent and verifies its
// checksum, as Checksum::verify does.
func (lw *Livewire) parseSnapshot(encoded string) (*snapshot, error) {
	generic, err := decodeJSON([]byte(encoded))
	if err != nil {
		return nil, ErrCorruptPayload
	}
	root, ok := generic.(map[string]any)
	if !ok {
		return nil, ErrCorruptPayload
	}
	data, okData := root["data"].(map[string]any)
	memo, okMemo := root["memo"].(map[string]any)
	sum, okSum := root["checksum"].(string)
	if !okData || !okMemo || !okSum {
		return nil, ErrCorruptPayload
	}
	if _, ok := memo["id"].(string); !ok {
		return nil, ErrCorruptPayload
	}
	if _, ok := memo["name"].(string); !ok {
		return nil, ErrCorruptPayload
	}
	expected, err := lw.checksum(data, memo)
	if err != nil {
		return nil, ErrCorruptPayload
	}
	if !hmac.Equal([]byte(expected), []byte(sum)) {
		return nil, ErrCorruptPayload
	}

	return &snapshot{Data: data, Memo: memo, Checksum: sum}, nil
}

// ErrCorruptPayload is a snapshot whose checksum doesn't match, as
// CorruptComponentPayloadException: the browser, or someone else, changed
// it.
var ErrCorruptPayload error = &payloadError{}

type payloadError struct{}

func (*payloadError) Error() string {
	return "livewire: the component's snapshot was tampered with or is corrupt"
}

func (*payloadError) StatusCode() int { return 419 }

// PayloadError is an update request that breaks a payload limit, such as
// LIVEWIRE_PAYLOAD_MAX_CALLS.
type PayloadError struct {
	Limit  string
	Actual int
	Max    int
	status int
}

func (e *PayloadError) Error() string {
	return fmt.Sprintf("livewire: the request's %s (%d) exceeds the limit of %d", e.Limit, e.Actual, e.Max)
}

// StatusCode is 413 for an oversized body and 422 for the other limits.
func (e *PayloadError) StatusCode() int {
	if e.status != 0 {
		return e.status
	}

	return http.StatusUnprocessableEntity
}

var errNotFound = errors.New("livewire: not found")
