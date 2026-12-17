// Copyright matttrach 2026

//go:build e2e

package e2e

import (
	"context"
	"crypto/sha1" //nolint:gosec // the processor's photo IDs are SHA-1 digests
	"encoding/hex"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/gruntwork-io/terratest/modules/retry"
)

// testProcessing checks that the processor recorded the original uploaded at key in the
// originals bucket, a test JPEG with the IPTC title title: S3 notifies it, it reads the photo's
// metadata, publishes its images, and puts the photo's record in the photo table, keyed by the
// first 12 hex digits of the SHA-1 of the key. It reads the table with the test's AWS
// credentials every 2 seconds while the notification is on its way, and returns the record's
// image keys by variant, or nil if there is no record.
func testProcessing(t *testing.T, region, table, key, title string) map[string]string {
	t.Helper()
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		t.Fatalf("Error loading the AWS configuration: %s", err)
	}
	client := dynamodb.NewFromConfig(cfg)
	sum := sha1.Sum([]byte(key)) //nolint:gosec // the processor's photo IDs are SHA-1 digests
	photoID := hex.EncodeToString(sum[:])[:12]
	var item map[string]types.AttributeValue
	_, err = retry.DoWithRetryE(t, "GetItem "+photoID, 75, 2*time.Second, func() (string, error) {
		out, err := client.GetItem(ctx, &dynamodb.GetItemInput{
			TableName:      aws.String(table),
			Key:            map[string]types.AttributeValue{"photo_id": &types.AttributeValueMemberS{Value: photoID}},
			ConsistentRead: aws.Bool(true),
		})
		if err != nil {
			return "", err
		}
		if out.Item == nil {
			return "", fmt.Errorf("no record of %s (%s) yet", key, photoID)
		}
		item = out.Item
		return "", nil
	})
	if err != nil {
		t.Errorf("Expected the processor to record %s in %s as %s: %s", key, table, photoID, err)
		return nil
	}
	want := map[string]string{
		"photo_id":     photoID,
		"source_key":   key,
		"title":        title,
		"species":      testKeywords[0],
		"species_slug": "horned-lark",
		"keywords":     `["Horned Lark","lark"]`,
		"width":        strconv.Itoa(testWidth),
		"height":       strconv.Itoa(testHeight),
	}
	keys := map[string]string{}
	for _, v := range testVariants {
		keys[v.name] = "images/horned-lark/" + photoID + "-" + v.name + ".webp"
		want[v.name+"_key"] = keys[v.name]
		want[v.name+"_width"] = strconv.Itoa(v.width)
		want[v.name+"_height"] = strconv.Itoa(v.width * testHeight / testWidth)
	}
	for k, v := range want {
		got, ok := item[k].(*types.AttributeValueMemberS)
		if !ok || got.Value != v {
			t.Errorf("Expected the record's %s to be %q, got %#v", k, v, item[k])
		}
	}
	return keys
}

// testVariants are the variants the processor publishes, with the width each has for the test
// JPEG: never wider than the original.
var testVariants = []struct {
	name  string
	width int
}{
	{"thumb", 400},
	{"medium", 1200},
	{"full", testWidth},
}
