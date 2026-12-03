// Package agekey parses the age keys bunker works with: post-quantum keys
// (age1pq1..., AGE-SECRET-KEY-PQ-1...) and classic X25519 keys (age1...,
// AGE-SECRET-KEY-1...), which age now calls legacy :)
package agekey

import (
	"errors"
	"fmt"
	"strings"

	"filippo.io/age"
)

// Recipient is a public key backups are encrypted to.
type Recipient interface {
	age.Recipient
	String() string
}

// Key is a private key together with its public key.
type Key struct {
	Identity  age.Identity
	Recipient Recipient
}

// ParseRecipient parses a public key of either kind.
func ParseRecipient(s string) (Recipient, error) {
	var r Recipient
	var err error
	switch {
	case strings.HasPrefix(s, "age1pq1"):
		r, err = age.ParseHybridRecipient(s)
	case strings.HasPrefix(s, "age1"):
		// Deprecated in age, but old keys stay supported.
		r, err = age.ParseX25519Recipient(s)
	default:
		return nil, errors.New("not an age public key (age1pq1... or age1...)")
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

// NewKey pairs a parsed private key with its public key.
func NewKey(id age.Identity) (Key, error) {
	switch id := id.(type) {
	case *age.HybridIdentity:
		return Key{id, id.Recipient()}, nil
	case *age.X25519Identity:
		return Key{id, id.Recipient()}, nil
	}
	return Key{}, fmt.Errorf("unsupported key type %T", id)
}
