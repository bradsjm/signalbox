// MRTR pass-through: the gateway binds the upstream requestState to the
// downstream client, method, and name in an HMAC envelope so no MRTR state
// lives in gateway memory.
package gateway

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MRTR envelope constants.
const (
	// mrtrVersion is the only accepted envelope format version.
	mrtrVersion = 1
	// mrtrTTL bounds one wrapped requestState to 10 min.
	mrtrTTL = 10 * time.Minute
	// mrtrKeyInfo is the HKDF info string for the requestState HMAC key.
	mrtrKeyInfo = "mrtr-request-state-v1"
)

// mrtrState is the payload wrapped into the downstream requestState. It
// binds the upstream state to one client, method, and exposed name with an
// expiry, following the MRTR spec recommendation.
type mrtrState struct {
	// V is the envelope format version.
	V int `json:"v"`
	// Sid is the owning upstream server ID.
	Sid string `json:"sid"`
	// Cid is the downstream client ID.
	Cid string `json:"cid"`
	// M is the downstream method: tools/call, prompts/get, or resources/read.
	M string `json:"m"`
	// N is the exposed tool, prompt, or resource URI.
	N string `json:"n"`
	// Rs is the upstream requestState to forward on retry.
	Rs string `json:"rs"`
	// Exp is the expiry in Unix seconds.
	Exp int64 `json:"exp"`
	// P is the ID of the pending call that waits for the answer to a bridged
	// legacy upstream elicitation; empty for a modern upstream round.
	P string `json:"p,omitempty"`
}

// mrtrSeal encodes one state payload as base64url JSON with an HMAC-SHA256
// tag from the store master key. The MRTR spec requires integrity of the
// state, and the gateway owns this codec because go-sdk has none.
func (g *Gateway) mrtrSeal(st mrtrState) (string, error) {
	// key holds the HMAC key derived from the master key.
	key, err := g.store.DeriveKey(mrtrKeyInfo)
	if err != nil {
		return "", err
	}
	// raw holds the JSON payload for encoding.
	raw, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	// payload holds the base64url payload covered by the tag.
	payload := base64.RawURLEncoding.EncodeToString(raw)
	// mac holds the HMAC-SHA256 tag over the payload.
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(payload))
	// tag holds the base64url tag.
	tag := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payload + "." + tag, nil
}

// mrtrForward prepares the downstream input-required fields for one
// upstream input-required result. A result without input requests and
// without state is load shedding: it passes through unsealed, with an empty
// non-nil request map, so the SDK retry logic of the downstream client or
// server still recognizes it and gives up early.
func (g *Gateway) mrtrForward(inputRequests mcp.InputRequestMap, st mrtrState) (mcp.InputRequestMap, string, error) {
	if len(inputRequests) == 0 && st.Rs == "" {
		return mcp.InputRequestMap{}, "", nil
	}
	// sealed holds the state bound to this client, method, and name.
	sealed, err := g.mrtrSeal(st)
	return inputRequests, sealed, err
}

// mrtrUnwrap verifies one downstream requestState and returns the payload
// with the upstream state and the pending call ID. An empty token means a
// first call, not a retry, and returns the zero payload. The tag, client,
// method, name, expiry, and owner server must all match; a replay on
// another tool of the same server fails the name check.
func (g *Gateway) mrtrUnwrap(token, clientID, method, name, serverID string) (mrtrState, error) {
	if token == "" {
		return mrtrState{}, nil
	}
	// key holds the HMAC key derived from the master key.
	key, err := g.store.DeriveKey(mrtrKeyInfo)
	if err != nil {
		return mrtrState{}, err
	}
	// payload holds the base64url state; tag holds its base64url HMAC.
	payload, tag, ok := strings.Cut(token, ".")
	if !ok {
		return mrtrState{}, errors.New("Invalid requestState.")
	}
	// mac holds the expected tag over the payload.
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(payload))
	// want holds the expected base64url tag.
	want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(tag), []byte(want)) {
		return mrtrState{}, errors.New("Invalid requestState.")
	}
	// raw holds the decoded payload for unmarshaling.
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return mrtrState{}, errors.New("Invalid requestState.")
	}
	// st holds the decoded state for the binding checks.
	var st mrtrState
	if err := json.Unmarshal(raw, &st); err != nil {
		return mrtrState{}, errors.New("Invalid requestState.")
	}
	if st.V != mrtrVersion || st.Cid != clientID || st.M != method || st.N != name ||
		st.Sid != serverID || time.Now().Unix() > st.Exp {
		return mrtrState{}, errors.New("Invalid requestState.")
	}
	return st, nil
}
