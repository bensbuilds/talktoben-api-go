package content

import (
	"context"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"talktoben.ai/services/api/internal/audience"
	"talktoben.ai/services/api/internal/knowledge"
	"talktoben.ai/services/api/internal/profile"
)

// s3API is the slice of the S3 client this package uses, so tests can fake it.
type s3API interface {
	GetObject(ctx context.Context, in *s3.GetObjectInput, optFns ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	ListObjectsV2(ctx context.Context, in *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
}

// newS3Client builds the real S3 client. Tests replace it with a fake.
var newS3Client = func(ctx context.Context, region string) (s3API, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(strings.TrimSpace(region)))
	if err != nil {
		return nil, fmt.Errorf("aws config: %w", err)
	}
	return s3.NewFromConfig(cfg), nil
}

func loadS3(ctx context.Context, bucket, region string) (Bundle, error) {
	client, err := newS3Client(ctx, region)
	if err != nil {
		return Bundle{}, err
	}

	profileRaw, err := getObject(ctx, client, bucket, "profile.json")
	if err != nil {
		return Bundle{}, err
	}
	doc, err := profile.Parse(profileRaw)
	if err != nil {
		return Bundle{}, err
	}

	mdKeys, err := listKeys(ctx, client, bucket, "knowledge/")
	if err != nil {
		return Bundle{}, fmt.Errorf("list knowledge/: %w", err)
	}
	files := make(map[string]string, len(mdKeys))
	for _, key := range mdKeys {
		if !strings.HasSuffix(key, ".md") {
			continue
		}
		raw, err := getObject(ctx, client, bucket, key)
		if err != nil {
			return Bundle{}, err
		}
		files[path.Base(key)] = string(raw)
	}
	bundle, err := knowledge.LoadMap(files)
	if err != nil {
		return Bundle{}, err
	}

	audKeys, err := listKeys(ctx, client, bucket, "audiences/")
	if err != nil {
		return Bundle{}, fmt.Errorf("list audiences/: %w", err)
	}
	audRaw := make(map[string][]byte, len(audKeys))
	for _, key := range audKeys {
		if !strings.HasSuffix(key, ".json") {
			continue
		}
		raw, err := getObject(ctx, client, bucket, key)
		if err != nil {
			return Bundle{}, err
		}
		audRaw[path.Base(key)] = raw
	}
	catalog, err := audience.LoadMap(audRaw)
	if err != nil {
		return Bundle{}, err
	}

	return Bundle{Profile: doc, Knowledge: bundle, Audiences: catalog}, nil
}

func getObject(ctx context.Context, client s3API, bucket, key string) ([]byte, error) {
	out, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, fmt.Errorf("s3://%s/%s: %w", bucket, key, err)
	}
	defer func() { _ = out.Body.Close() }()
	raw, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, fmt.Errorf("read s3://%s/%s: %w", bucket, key, err)
	}
	return raw, nil
}

func listKeys(ctx context.Context, client s3API, bucket, prefix string) ([]string, error) {
	var keys []string
	paginator := s3.NewListObjectsV2Paginator(client, &s3.ListObjectsV2Input{
		Bucket: aws.String(bucket),
		Prefix: aws.String(prefix),
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, obj := range page.Contents {
			if obj.Key == nil || strings.HasSuffix(*obj.Key, "/") {
				continue
			}
			keys = append(keys, *obj.Key)
		}
	}
	return keys, nil
}
