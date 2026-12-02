package db

import "testing"

func TestMatchBlockedRule(t *testing.T) {
	rules := []BlockedName{
		{Pattern: "paypal", Match: "contains"},
		{Pattern: "binance", Match: "prefix"},
		{Pattern: "metamask", Match: "exact"},
	}
	cases := map[string]string{
		"app":              "app", // built-in
		"pay-pa1-login":    "paypal",
		"secure-paypal":    "paypal",
		"binance-support":  "binance",
		"my-binance":       "",
		"metamask":         "metamask",
		"metamask-wallet":  "",
		"coffee-shop-demo": "",
	}
	for in, want := range cases {
		if got := MatchBlockedRule(in, rules); got != want {
			t.Errorf("%s: got %q want %q", in, got, want)
		}
	}
}

func TestGlobRules(t *testing.T) {
	rules := []BlockedName{
		{Pattern: "paypa*", Match: "glob"},
		{Pattern: "*-login", Match: "glob"},
		{Pattern: "deployzy*", Match: "glob"},
	}
	cases := map[string]string{
		"paypal":         "paypa*",
		"paypa1-secure":  "paypa*",
		"pay-pal":        "paypa*", // hyphen stripped
		"my-paypal":      "",       // doesn't start with it
		"bank-login":     "*-login",
		"banklogin":      "*-login", // normalised: hyphen-insensitive
		"login-page":     "",
		"dep1oyzy-app":   "deployzy*",
		"deployzyhost":   "deployzy*",
		"my-deployzy":    "",
	}
	for in, want := range cases {
		if got := MatchBlockedRule(in, rules); got != want {
			t.Errorf("%s: got %q want %q", in, got, want)
		}
	}
}
