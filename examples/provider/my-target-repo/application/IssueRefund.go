// Copyright (c) HashiCorp, Inc.

package application

import refunds "example.com/mytarget/domain/refunds"

type IssueRefund struct {
	payments refunds.PaymentReader
}
