// Command seed creates sample buckets on a test S3 service for scripts/gui-smoke.sh:
//
//   - demo:         a small, tidy bucket used for the README screenshots;
//   - archive-2026: edge cases — 1005 objects in one folder (paging), a very long
//     name, special characters and a PNG image for the preview;
//   - osm-perm:     for keys limited to this one bucket (scripts/lib-s3.sh).
//
// Usage: go run ./tools/seed <endpoint> <access-key> <secret-key>
package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func main() {
	if len(os.Args) != 4 {
		log.Fatal("usage: seed <endpoint> <access-key> <secret-key>")
	}
	c := s3.New(s3.Options{
		Region: "us-east-1", BaseEndpoint: aws.String(os.Args[1]), UsePathStyle: true,
		Credentials: credentials.NewStaticCredentialsProvider(os.Args[2], os.Args[3], ""),
	})
	ctx := context.Background()

	seed(ctx, c, "demo", map[string][]byte{
		"README.md":             []byte("# Demo\n\nSample data for the Object Storage Manager screenshots.\n\n这是对象存储管理器的示例数据。\n"),
		"config/app.yaml":       []byte("server:\n  port: 8080\n"),
		"logs/2026-12-11.log":   bytes.Repeat([]byte("INFO request ok\n"), 200),
		"images/":               nil,
		"backup/db-2026.sql.gz": bytes.Repeat([]byte("x"), 3<<20),
		"中文目录/说明.txt":           []byte("中文文件名测试"),
	})

	edge := map[string][]byte{
		"photo.png":   gradientPNG(480, 300),
		"a b#c%?.txt": []byte("special characters in the key"),
		strings.Repeat("very-long-file-name-", 12) + "end.txt": []byte("long name"),
	}
	for i := 0; i < 1005; i++ {
		edge[fmt.Sprintf("many/item-%04d.txt", i)] = []byte(fmt.Sprint(i))
	}
	seed(ctx, c, "archive-2026", edge)

	// Bucket for the restricted identities of scripts/lib-s3.sh.
	seed(ctx, c, "osm-perm", map[string][]byte{
		"shared/report.txt": []byte("Visible to keys limited to this bucket.\n"),
		"shared/data.csv":   []byte("id,value\n1,42\n"),
	})
}

func seed(ctx context.Context, c *s3.Client, bucket string, objs map[string][]byte) {
	if _, err := c.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		log.Fatal(err)
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for k, v := range objs {
		wg.Add(1)
		sem <- struct{}{}
		go func(k string, v []byte) {
			defer func() { <-sem; wg.Done() }()
			if _, err := c.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(k), Body: bytes.NewReader(v)}); err != nil {
				log.Fatal(err)
			}
		}(k, v)
	}
	wg.Wait()
	fmt.Printf("seeded %s: %d objects\n", bucket, len(objs))
}

func gradientPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(59 + 65*x/w), uint8(123 - 31*y/h), 255, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		log.Fatal(err)
	}
	return buf.Bytes()
}
