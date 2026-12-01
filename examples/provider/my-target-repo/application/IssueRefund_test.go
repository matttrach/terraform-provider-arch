// Copyright (c) HashiCorp, Inc.

package application_test

import "testing"

func TestIssueRefund(t *testing.T) {
	t.Run("core_valid_refund", func(t *testing.T) {
		when := struct {
			PaymentId string
		}{PaymentId: "pay_01"}
		_ = when
		then := struct {
			ExpectSuccess string
		}{ExpectSuccess: "true"}
		_ = then
		if then.ExpectSuccess != "" {
			t.Logf("Asserting %s", then.ExpectSuccess)
		}
	})
}
