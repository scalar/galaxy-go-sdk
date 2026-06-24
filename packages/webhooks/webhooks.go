// File generated from our OpenAPI spec by Scalar. See README.md for details.

// Package webhooks implements standard-webhooks signature verification
// (https://github.com/standard-webhooks/standard-webhooks) using only the
// standard library, so generated SDKs verify webhook payloads without any
// external dependency.
package webhooks

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"hash"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DefaultTolerance bounds how far a webhook timestamp may drift from "now"
// (in either direction) before verification fails, limiting replay windows.
const DefaultTolerance = 5 * time.Minute

// secretPrefix is the optional standard-webhooks secret prefix; the remainder
// of the secret is base64.
const secretPrefix = "whsec_"

// versionPrefix marks the signature scheme inside the signature header.
const versionPrefix = "v1,"

// Verify checks a standard-webhooks signature: the configured HMAC of
// "{id}.{timestamp}.{payload}" keyed with the base64-decoded secret must match
// one of the space-separated "v1,<base64>" entries in the signature header,
// and the timestamp must be within tolerance of now. Comparison is
// constant-time. Header names are parameters so generated SDKs can honor
// spec-configured header conventions; pass the standard "webhook-id",
// "webhook-timestamp", and "webhook-signature" names otherwise. Algorithm
// must be one of "hmac-sha1", "hmac-sha256", or "hmac-sha512".
func Verify(
	payload []byte,
	headers http.Header,
	secret string,
	now time.Time,
	tolerance time.Duration,
	algorithm string,
	idHeader string,
	timestampHeader string,
	signatureHeader string,
) error {
	id := headers.Get(idHeader)
	timestamp := headers.Get(timestampHeader)
	signatures := headers.Get(signatureHeader)
	if id == "" || timestamp == "" || signatures == "" {
		return fmt.Errorf("webhooks: missing required header %q, %q, or %q", idHeader, timestampHeader, signatureHeader)
	}

	unix, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return fmt.Errorf("webhooks: invalid timestamp header %q: %w", timestampHeader, err)
	}
	at := time.Unix(unix, 0)
	if tolerance <= 0 {
		tolerance = DefaultTolerance
	}
	if at.Before(now.Add(-tolerance)) {
		return errors.New("webhooks: timestamp too old")
	}
	if at.After(now.Add(tolerance)) {
		return errors.New("webhooks: timestamp too new")
	}

	expected, err := SignWithAlgorithm(id, timestamp, payload, secret, algorithm)
	if err != nil {
		return err
	}
	for _, candidate := range strings.Fields(signatures) {
		raw, ok := strings.CutPrefix(candidate, versionPrefix)
		if !ok {
			continue
		}
		// hmac.Equal is constant-time, so a forged signature cannot be probed
		// byte-by-byte through timing differences.
		if hmac.Equal([]byte(raw), []byte(expected)) {
			return nil
		}
	}
	return errors.New("webhooks: no matching signature found")
}

// Sign computes the base64 standard-webhooks v1 signature (without the "v1,"
// prefix) over "{id}.{timestamp}.{payload}". Exposed so tests and local
// tooling can craft valid signed payloads. It uses the default HMAC-SHA256
// algorithm.
func Sign(id string, timestamp string, payload []byte, secret string) (string, error) {
	return SignWithAlgorithm(id, timestamp, payload, secret, "hmac-sha256")
}

// SignWithAlgorithm computes the base64 standard-webhooks v1 signature
// (without the "v1," prefix) over "{id}.{timestamp}.{payload}" using one of
// the HMAC algorithms supported by generated SDKs.
func SignWithAlgorithm(id string, timestamp string, payload []byte, secret string, algorithm string) (string, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, secretPrefix))
	if err != nil {
		return "", fmt.Errorf("webhooks: invalid secret: %w", err)
	}
	hashFunc, err := hashForAlgorithm(algorithm)
	if err != nil {
		return "", err
	}
	mac := hmac.New(hashFunc, key)
	mac.Write([]byte(id))
	mac.Write([]byte("."))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(payload)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

// hashForAlgorithm maps config-level algorithm names onto stdlib HMAC hashes.
func hashForAlgorithm(algorithm string) (func() hash.Hash, error) {
	switch algorithm {
	case "hmac-sha1":
		return sha1.New, nil
	case "hmac-sha256":
		return sha256.New, nil
	case "hmac-sha512":
		return sha512.New, nil
	default:
		return nil, fmt.Errorf("webhooks: unsupported signature algorithm %q", algorithm)
	}
}
