// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

// Package vaultunseal implements an interactive, fixed-purpose Vault runbook.
// It has no persistence, command templates, token support or automatic retries.
package vaultunseal

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
)

const (
	MaxShares = 10
	MaxInput  = 66
)

// Keys owns decoded shares for one run. Neither the presentation model nor
// the progress channel ever receives them.
type Keys struct {
	shares [MaxShares][33]byte
	sizes  [MaxShares]int
	count  int
}

func (*Keys) String() string   { return "[masked]" }
func (*Keys) GoString() string { return "[masked]" }
func (k *Keys) Clear()         { *k = Keys{} }

// Add accepts a single raw 256-bit Vault key or a 33-byte Shamir share.
// Decode before checking duplicates so a hex/Base64 pair counts only once.
func (k *Keys) Add(input []byte, threshold int) error {
	if k.count >= MaxShares {
		return errors.New("too many shares")
	}
	var scratch [34]byte
	defer clear(scratch[:])
	src := bytes.TrimSpace(input)
	var n int
	var err error
	switch len(src) {
	case 64, 66:
		n, err = hex.Decode(scratch[:], src)
	case 44:
		n, err = base64.StdEncoding.Strict().Decode(scratch[:], src)
	case 43:
		n, err = base64.RawStdEncoding.Strict().Decode(scratch[:], src)
	}
	if err != nil || (n != 33 && (n != 32 || threshold != 1)) {
		return errors.New("use a Vault unseal share in Base64 or hex")
	}
	for i := range k.count {
		if bytes.Equal(scratch[:n], k.shares[i][:k.sizes[i]]) {
			return errors.New("duplicate share")
		}
	}
	copy(k.shares[k.count][:], scratch[:n])
	k.sizes[k.count] = n
	k.count++
	return nil
}

func (k *Keys) valid(threshold int) bool {
	if threshold < 1 || threshold > MaxShares || k.count != threshold {
		return false
	}
	for i := range k.count {
		if threshold > 1 && k.sizes[i] != 33 {
			return false
		}
	}
	return true
}
