// Copyright matttrach 2026

package ir_test

import (
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

func TestGoName(t *testing.T) {
	testCases := []struct {
		in   string
		want string
	}{
		{"amount", "Amount"},
		{"amount_positive", "AmountPositive"},
		{"payment_id", "PaymentID"},
		{"callback_url", "CallbackURL"},
		{"api_key_id", "APIKeyID"},
		{"utf8_name", "UTF8Name"},
		{"line2", "Line2"},
	}
	for _, tc := range testCases {
		t.Run(tc.in, func(t *testing.T) {
			if got := ir.GoName(tc.in); got != tc.want {
				t.Errorf("GoName(%q) = %q; want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestTSName(t *testing.T) {
	testCases := []struct {
		in   string
		want string
	}{
		{"amount", "amount"},
		{"amount_positive", "amountPositive"},
		{"payment_id", "paymentId"},
		{"api_key_id", "apiKeyId"},
		{"line2", "line2"},
	}
	for _, tc := range testCases {
		t.Run(tc.in, func(t *testing.T) {
			if got := ir.TSName(tc.in); got != tc.want {
				t.Errorf("TSName(%q) = %q; want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestIsSnakeCase(t *testing.T) {
	for _, name := range []string{"amount", "amount_positive", "line2", "a_b_c"} {
		if !ir.IsSnakeCase(name) {
			t.Errorf("IsSnakeCase(%q) = false; want true", name)
		}
	}
	for _, name := range []string{"", "Amount", "amountPositive", "_amount", "amount_", "amount__x", "2fa", "amount-x", "amount x"} {
		if ir.IsSnakeCase(name) {
			t.Errorf("IsSnakeCase(%q) = true; want false", name)
		}
	}
}
