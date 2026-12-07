// Package oidc is the Identity of a shared server: a person is who the
// customer's OpenID Connect provider says, by an ID token the provider
// signed. go-oidc reads each provider's discovery document and checks an ID
// token's signature, issuer, audience and expiry; x/oauth2 runs the device
// flow, in which an Engine with no browser signs in by a code a person types
// on another device. Nothing of either protocol is written here.
//
// A principal is the provider's subject under its issuer, never a name the
// caller sends. Current, who runs this process, is the local Identity's,
// handed in, as no provider knows the OS user. oidc stores no token and no
// password anywhere (R6): DeviceSignIn hands the ID token back to its
// caller and keeps nothing, and the provider's access and refresh tokens
// are dropped.
package oidc

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Provider is one OpenID Connect provider the server takes people from:
// its issuer, as its discovery document names itself, the client skein is
// registered as there, and any scopes beyond openid.
type Provider struct {
	Issuer   string
	ClientID string
	Scopes   []string
}

// How long a call to a provider may take: discovery and a token's check,
// and a device sign-in, which waits on a person, when the provider sets no
// expiry on its code.
const (
	callTimeout   = 30 * time.Second
	signInTimeout = 15 * time.Minute
)

// ErrNoProvider is a token checked, or a sign-in asked, of an OIDC with no
// provider by that name.
var ErrNoProvider = errors.New("no such identity provider")

// An OIDC is the Identity of the people its providers sign in.
type OIDC struct {
	providers map[string]Provider
	// local is who runs this process, the OS user's Identity.
	local spec.Identity
	// roles is the roles of a principal a provider signed in, by its ID.
	roles func(id string) []spec.Role
	// tell says to the person where to sign in and the code to type:
	// go-console's ui.Session.Info where a command wires it.
	tell func(format string, a ...any)

	mu        sync.Mutex
	verifiers map[string]*oidc.IDTokenVerifier
	endpoints map[string]oauth2.Endpoint
}

var _ spec.Identity = (*OIDC)(nil)

// New is the Identity of the people providers sign in, by name, each
// holding the roles roles gives their ID, beside local, who runs this
// process. tell is told each device sign-in's address and code.
func New(providers map[string]Provider, local spec.Identity, roles func(id string) []spec.Role, tell func(format string, a ...any)) *OIDC {
	return &OIDC{
		providers: maps.Clone(providers),
		local:     local,
		roles:     roles,
		tell:      tell,
		verifiers: map[string]*oidc.IDTokenVerifier{},
		endpoints: map[string]oauth2.Endpoint{},
	}
}

// discover reads the provider called name's discovery document, once: its
// ID tokens' verifier and its endpoints. A discovery that fails is read
// again on the next call.
func (o *OIDC) discover(ctx context.Context, name string) (*oidc.IDTokenVerifier, oauth2.Endpoint, error) {
	p, ok := o.providers[name]
	if !ok {
		return nil, oauth2.Endpoint{}, fmt.Errorf("%w: %q (there are %s)", ErrNoProvider, name, strings.Join(o.names(), ", "))
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if v := o.verifiers[name]; v != nil {
		return v, o.endpoints[name], nil
	}
	prov, err := oidc.NewProvider(ctx, p.Issuer) // its key set keeps ctx's values, never its end
	if err != nil {
		return nil, oauth2.Endpoint{}, fmt.Errorf("identity provider %s can't be read: %w", name, err)
	}
	v := prov.Verifier(&oidc.Config{ClientID: p.ClientID})
	o.verifiers[name], o.endpoints[name] = v, prov.Endpoint()
	return v, prov.Endpoint(), nil
}

// names are the providers' names, sorted.
func (o *OIDC) names() []string { return slices.Sorted(maps.Keys(o.providers)) }

// principal is who an ID token the provider checked names: its subject
// under its issuer, with that ID's roles.
func (o *OIDC) principal(t *oidc.IDToken) spec.Principal {
	id := t.Issuer + "#" + t.Subject
	return spec.Principal{ID: id, Roles: o.roles(id)}
}

// Verify is the principal an ID token one of the providers signed stands
// for: its signature, issuer, audience and expiry checked by go-oidc. A
// token no provider takes is refused, with each provider's reason.
func (o *OIDC) Verify(token spec.Token) (spec.Principal, error) {
	if token == "" {
		return spec.Principal{}, errors.New("no token to check")
	}
	if len(o.providers) == 0 {
		return spec.Principal{}, fmt.Errorf("%w: none is set", ErrNoProvider)
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout) //nolint:forbidigo // go.concurrency.1: the Identity port takes no context; bounded by callTimeout
	defer cancel()
	var why []error
	for _, name := range o.names() {
		v, _, err := o.discover(ctx, name)
		if err != nil {
			why = append(why, err)
			continue
		}
		t, err := v.Verify(ctx, string(token))
		if err != nil {
			why = append(why, fmt.Errorf("%s: %w", name, err))
			continue
		}
		return o.principal(t), nil
	}
	return spec.Principal{}, fmt.Errorf("the token is no provider's: %w", errors.Join(why...))
}

// DeviceSignIn signs a person in at the provider called provider by the
// device flow: tell is told the address and the code to type there, and
// the ID token the provider then hands back, checked as Verify checks one,
// is returned. Nothing is kept.
func (o *OIDC) DeviceSignIn(provider string) (spec.Token, error) {
	ctx, cancel := context.WithTimeout(context.Background(), signInTimeout) //nolint:forbidigo // go.concurrency.1: the Identity port takes no context; bounded by signInTimeout and the code's expiry
	defer cancel()
	v, ep, err := o.discover(ctx, provider)
	if err != nil {
		return "", err
	}
	if ep.DeviceAuthURL == "" {
		return "", fmt.Errorf("identity provider %s offers no device sign-in: its discovery document names no device_authorization_endpoint", provider)
	}
	p := o.providers[provider]
	cfg := oauth2.Config{ClientID: p.ClientID, Endpoint: ep, Scopes: append([]string{oidc.ScopeOpenID}, p.Scopes...)}
	da, err := cfg.DeviceAuth(ctx)
	if err != nil {
		return "", fmt.Errorf("identity provider %s refused a device sign-in: %w", provider, err)
	}
	if da.VerificationURIComplete != "" {
		o.tell("Sign in at %s (the code %s is filled in)", da.VerificationURIComplete, da.UserCode)
	} else {
		o.tell("Sign in at %s with the code %s", da.VerificationURI, da.UserCode)
	}
	tok, err := cfg.DeviceAccessToken(ctx, da)
	if err != nil {
		return "", fmt.Errorf("the sign-in at %s did not finish: %w", provider, err)
	}
	raw, _ := tok.Extra("id_token").(string) //nolint:errcheck // a missing or other-typed id_token is "", refused below
	if raw == "" {
		return "", fmt.Errorf("identity provider %s signed the person in and sent no ID token", provider)
	}
	if _, err := v.Verify(ctx, raw); err != nil {
		return "", fmt.Errorf("identity provider %s sent an ID token that does not check: %w", provider, err)
	}
	return spec.Token(raw), nil
}

// fromProvider is whether id is a principal one of the providers signed in.
func (o *OIDC) fromProvider(id string) bool {
	for _, p := range o.providers {
		if strings.HasPrefix(id, p.Issuer+"#") {
			return true
		}
	}
	return false
}

// Roles is the roles p holds: a signed-in person's by its ID, the local
// Identity's for anyone else, and none for nobody.
func (o *OIDC) Roles(p spec.Principal) []spec.Role {
	switch {
	case p.ID == "":
		return nil
	case o.fromProvider(p.ID):
		return o.roles(p.ID)
	}
	return o.local.Roles(p)
}

// Current is who runs this process, as the local Identity says.
func (o *OIDC) Current() spec.Principal { return o.local.Current() }
