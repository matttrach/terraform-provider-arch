// Copyright matttrach 2026

//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/gruntwork-io/terratest/modules/retry"
)

// testProcessing checks that the processor recorded the original uploaded at key in the
// originals bucket: S3 notifies it, and it puts the photo's record in the photo table. It reads
// the table with the test's AWS credentials, retrying while the notification is on its way.
func testProcessing(t *testing.T, region, bucket, table, key string) {
	t.Helper()
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		t.Fatalf("Error loading the AWS configuration: %s", err)
	}
	client := dynamodb.NewFromConfig(cfg)
	var item map[string]types.AttributeValue
	_, err = retry.DoWithRetryE(t, "GetItem "+key, 30, 5*time.Second, func() (string, error) {
		out, err := client.GetItem(ctx, &dynamodb.GetItemInput{
			TableName:      aws.String(table),
			Key:            map[string]types.AttributeValue{"photo_id": &types.AttributeValueMemberS{Value: key}},
			ConsistentRead: aws.Bool(true),
		})
		if err != nil {
			return "", err
		}
		if out.Item == nil {
			return "", fmt.Errorf("no record of %s yet", key)
		}
		item = out.Item
		return "", nil
	})
	if err != nil {
		t.Fatalf("Expected the processor to record %s in %s: %s", key, table, err)
	}
	want := map[string]string{"photo_id": key, "source_key": key, "bucket": bucket}
	for k, v := range want {
		got, ok := item[k].(*types.AttributeValueMemberS)
		if !ok || got.Value != v {
			t.Errorf("Expected the record's %s to be %q, got %#v", k, v, item[k])
		}
	}
}
