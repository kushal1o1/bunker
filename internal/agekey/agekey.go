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
	case strings.HasPrefix(strings.ToUpper(s), "AGE-SECRET-KEY-"):
		// Never echo it: this error reaches logs and config check output.
		return nil, errors.New("this is a private key (AGE-SECRET-KEY-...), not a public key: " +
			"remove it, put the output of bunker keygen --public here, and treat the key as exposed")
	case strings.HasPrefix(s, "age1pq1"):
		r, err = age.ParseHybridRecipient(s)
	case strings.HasPrefix(s, "age1"):
		// Deprecated in age, but old keys stay supported.
		r, err = age.ParseX25519Recipient(s)
	default:
		return nil, errors.New("not an age public key (age1pq1... or age1...)")
	}
	if err != nil {
		return nil, fmt.Errorf("not an age public key: %w", err)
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

// PostQuantum reports whether a public key string is post-quantum. Classic
// X25519 keys (age1...) could be broken by a future quantum computer.
func PostQuantum(recipient string) bool {
	return strings.HasPrefix(recipient, "age1pq1")
}

// Short shortens a public key for messages: post-quantum keys are about
// 1,960 characters. The start and end are enough to tell keys apart.
func Short(recipient string) string {
	if len(recipient) <= 40 {
		return recipient
	}
	return recipient[:16] + "..." + recipient[len(recipient)-10:]
}

// Kind names the kind of key, for messages.
func Kind(recipient string) string {
	if PostQuantum(recipient) {
		return "post-quantum"
	}
	return "classic, not post-quantum"
}

// Describe is Short plus the kind of key, for messages.
func Describe(recipient string) string {
	return Short(recipient) + " (" + Kind(recipient) + ")"
}

// ClassicWarning explains what to do about a classic key on the machine
// that holds the private key.
const ClassicWarning = "encrypting to a classic age key, which a future quantum computer could break: " +
	"run 'bunker keygen --rotate' to switch to a post-quantum key"
