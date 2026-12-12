package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kushal1o1/bunker/internal/model"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Credentials come from the environment only, never from bunker.yaml.
const (
	EnvAccessKey    = "AWS_ACCESS_KEY_ID"
	EnvSecretKey    = "AWS_SECRET_ACCESS_KEY"
	EnvSessionToken = "AWS_SESSION_TOKEN"
)

// s3PartSize is the multipart chunk for streamed uploads. One part per
// upload is held in memory, and S3 allows 10,000 parts, so this caps one
// artifact at 320 GiB while keeping memory at 32 MiB per upload in flight.
const s3PartSize = 32 << 20

// S3Store keeps snapshots in an S3-compatible bucket under
// <prefix><server>/<snapshot>/.
type S3Store struct {
	client *minio.Client
	bucket string
	prefix string
}

// NewS3Store builds a client from the config and the environment. It does not
// contact the bucket; Check does.
func NewS3Store(spec model.S3Spec) (*S3Store, error) {
	return newS3Store(spec, nil)
}

// newS3Store takes an optional transport, which tests use to trust a fake
// server's certificate.
func newS3Store(spec model.S3Spec, transport http.RoundTripper) (*S3Store, error) {
	access, secret := os.Getenv(EnvAccessKey), os.Getenv(EnvSecretKey)
	if access == "" || secret == "" {
		return nil, fmt.Errorf("S3 credentials not found: set %s and %s", EnvAccessKey, EnvSecretKey)
	}
	u, err := url.Parse(spec.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("storage.s3.endpoint: %w", err)
	}
	client, err := minio.New(u.Host, &minio.Options{
		Creds:        credentials.NewStaticV4(access, secret, os.Getenv(EnvSessionToken)),
		Secure:       u.Scheme == "https",
		Region:       spec.Region,
		BucketLookup: minio.BucketLookupAuto,
		Transport:    transport,
	})
	if err != nil {
		return nil, fmt.Errorf("s3 client: %w", err)
	}
	return &S3Store{client: client, bucket: spec.Bucket, prefix: spec.Prefix}, nil
}

func (s *S3Store) Name() string  { return "s3" }
func (s *S3Store) Where() string { return "s3://" + s.bucket + "/" + s.prefix }

// Check confirms the bucket exists and the credentials can reach it, so a
// run fails once, up front, instead of once per server.
func (s *S3Store) Check(ctx context.Context) error {
	ok, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("s3 bucket %q: %w", s.bucket, err)
	}
	if !ok {
		return fmt.Errorf("s3 bucket %q does not exist (bunker never creates buckets)", s.bucket)
	}
	return nil
}

func (s *S3Store) snapshotPrefix(server, snapshot string) string {
	return s.prefix + server + "/" + snapshot + "/"
}

func (s *S3Store) key(server, snapshot, file string) string {
	return s.snapshotPrefix(server, snapshot) + file
}

// Create streams the artifact as a multipart upload of unknown size: the
// bytes go straight from the pipeline to the bucket with no temp file.
func (s *S3Store) Create(ctx context.Context, server, snapshot, file string) (ArtifactWriter, error) {
	if err := checkNames(server, snapshot); err != nil {
		return nil, err
	}
	key := s.key(server, snapshot, file)
	pr, pw := io.Pipe()
	w := &s3Writer{store: s, key: key, pw: pw, done: make(chan error, 1)}
	go func() {
		_, err := s.client.PutObject(ctx, s.bucket, key, pr, -1, minio.PutObjectOptions{
			ContentType: "application/octet-stream",
			PartSize:    s3PartSize,
		})
		// Unblock a writer stuck in Write if the upload failed early.
		pr.CloseWithError(err)
		w.done <- err
	}()
	return w, nil
}

type s3Writer struct {
	store *S3Store
	key   string
	pw    *io.PipeWriter
	done  chan error
	err   error
	ended bool
}

func (w *s3Writer) Write(p []byte) (int, error) { return w.pw.Write(p) }

func (w *s3Writer) wait() error {
	if !w.ended {
		w.ended = true
		w.err = <-w.done
	}
	return w.err
}

func (w *s3Writer) Commit() error {
	w.pw.Close()
	if err := w.wait(); err != nil {
		return fmt.Errorf("s3 upload %s: %w", w.key, err)
	}
	return nil
}

var errAborted = errors.New("upload aborted")

// Abort fails the upload so minio-go abandons the multipart upload, then
// removes any parts it could not clean up itself (it uses the run's ctx,
// which is already cancelled after Ctrl-C).
func (w *s3Writer) Abort() {
	w.pw.CloseWithError(errAborted)
	w.wait()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	w.store.client.RemoveIncompleteUpload(ctx, w.store.bucket, w.key)
}

// Files an agent writes next to its snapshots. They are not snapshot
// folders, so List ignores them.
const (
	// StatusName is rewritten after every agent run.
	StatusName = "status.json"
	// CheckName is written by `bunker agent check` to prove uploads work.
	CheckName = "check.json"
)

// PutServerFile writes <prefix><server>/<name>, where name is StatusName or
// CheckName.
func (s *S3Store) PutServerFile(ctx context.Context, server, name string, data []byte) error {
	if err := checkServer(server); err != nil {
		return err
	}
	if name != StatusName && name != CheckName {
		return fmt.Errorf("refusing to write %q next to snapshots", name)
	}
	key := s.prefix + server + "/" + name
	_, err := s.client.PutObject(ctx, s.bucket, key, strings.NewReader(string(data)), int64(len(data)),
		minio.PutObjectOptions{ContentType: "application/json"})
	if err != nil {
		return fmt.Errorf("s3 upload %s: %w", key, err)
	}
	return nil
}

// maxServerFile bounds a status.json or check.json read, so a broken or
// hostile object cannot exhaust memory.
const maxServerFile = 1 << 20

// GetServerFile reads <prefix><server>/<name>. A missing object is an error
// wrapping fs.ErrNotExist.
func (s *S3Store) GetServerFile(ctx context.Context, server, name string) ([]byte, error) {
	if err := checkServer(server); err != nil {
		return nil, err
	}
	key := s.prefix + server + "/" + name
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, s3Err(key, err)
	}
	defer obj.Close()
	data, err := io.ReadAll(io.LimitReader(obj, maxServerFile))
	if err != nil {
		return nil, s3Err(key, err)
	}
	return data, nil
}

func (s *S3Store) PutManifest(ctx context.Context, m *Manifest) error {
	if err := checkNames(m.Server, m.Snapshot); err != nil {
		return err
	}
	data, err := marshalManifest(m)
	if err != nil {
		return err
	}
	key := s.key(m.Server, m.Snapshot, ManifestName)
	_, err = s.client.PutObject(ctx, s.bucket, key, strings.NewReader(string(data)), int64(len(data)),
		minio.PutObjectOptions{ContentType: "application/json"})
	if err != nil {
		return fmt.Errorf("s3 upload %s: %w", key, err)
	}
	return nil
}

func (s *S3Store) Open(ctx context.Context, server, snapshot, file string) (io.ReadCloser, error) {
	key := s.key(server, snapshot, file)
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, s3Err(key, err)
	}
	// GetObject is lazy; Stat surfaces a missing key now rather than on the
	// first Read, so callers can tell "missing" from "corrupt".
	if _, err := obj.Stat(); err != nil {
		obj.Close()
		return nil, s3Err(key, err)
	}
	return obj, nil
}

// s3Err maps a missing key to fs.ErrNotExist, like a missing local file.
func s3Err(key string, err error) error {
	if code := minio.ToErrorResponse(err).Code; code == minio.NoSuchKey || code == "NotFound" {
		return fmt.Errorf("s3 %s: %w", key, fs.ErrNotExist)
	}
	return fmt.Errorf("s3 %s: %w", key, err)
}

// manifestReaders is how many manifests List fetches at once. Each fetch is
// one small GET, so the wait is the network round trip, not the bandwidth.
const manifestReaders = 8

// List finds snapshot "folders" under the server's prefix and reads each
// manifest, several at a time. Keys that are not snapshot IDs are ignored,
// as locally. The result stays newest first.
func (s *S3Store) List(ctx context.Context, server string) ([]SnapshotInfo, error) {
	ids, err := s.SnapshotIDs(ctx, server)
	if err != nil {
		return nil, err
	}
	out := make([]SnapshotInfo, len(ids))
	sem := make(chan struct{}, manifestReaders)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			created, _ := time.Parse(snapshotLayout, id)
			info := SnapshotInfo{ID: id, Created: created}
			man, err := s.readManifest(ctx, server, id)
			switch {
			case err == nil:
				info.Status, info.Manifest = Complete, man
			case errors.Is(err, fs.ErrNotExist):
				info.Status = NoManifest
			default:
				info.Status, info.Err = BadManifest, err
			}
			out[i] = info
		}()
	}
	wg.Wait()
	return out, nil
}

// SnapshotIDs is one LIST of the server's snapshot "folders", newest first.
func (s *S3Store) SnapshotIDs(ctx context.Context, server string) ([]string, error) {
	base := s.prefix + server + "/"
	var ids []string
	for obj := range s.client.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: base}) {
		if obj.Err != nil {
			return nil, fmt.Errorf("s3 list %s: %w", base, obj.Err)
		}
		if !strings.HasSuffix(obj.Key, "/") {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(obj.Key, base), "/")
		if _, err := time.Parse(snapshotLayout, id); err != nil {
			continue
		}
		ids = append(ids, id)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	return ids, nil
}

func (s *S3Store) Manifest(ctx context.Context, server, snapshot string) (*Manifest, error) {
	m, err := s.readManifest(ctx, server, snapshot)
	if err != nil && errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read manifest %s: %w", s.Where()+server+"/"+snapshot+"/"+ManifestName, err)
	}
	return m, err
}

// readManifest is a single GET. Open would add a HEAD first (Stat), which
// List would pay once per snapshot; here a missing key still comes back as
// fs.ErrNotExist, from the read.
func (s *S3Store) readManifest(ctx context.Context, server, snapshot string) (*Manifest, error) {
	key := s.key(server, snapshot, ManifestName)
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, s3Err(key, err)
	}
	defer obj.Close()
	data, err := io.ReadAll(obj)
	if err != nil {
		return nil, s3Err(key, err)
	}
	return ParseManifest(data, "s3://"+s.bucket+"/"+s.key(server, snapshot, ManifestName))
}

// Delete removes every object of one snapshot.
func (s *S3Store) Delete(ctx context.Context, server, snapshot string) error {
	if err := checkNames(server, snapshot); err != nil {
		return err
	}
	prefix := s.snapshotPrefix(server, snapshot)
	// The manifest goes first: if the rest fails, what is left has no
	// manifest and never looks complete. Removing a missing key succeeds.
	if err := s.client.RemoveObject(ctx, s.bucket, prefix+ManifestName, minio.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("delete s3://%s/%s: %w", s.bucket, prefix+ManifestName, err)
	}

	// A listing error arrives as an object with Err set; RemoveObjects would
	// take it for a key, so it is kept back and reported instead.
	listed := s.client.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true})
	objects := make(chan minio.ObjectInfo)
	var listErr error
	forwarded := make(chan struct{})
	go func() {
		defer close(forwarded)
		defer close(objects)
		for obj := range listed {
			if obj.Err != nil {
				if listErr == nil {
					listErr = fmt.Errorf("s3 list %s: %w", prefix, obj.Err)
				}
				continue
			}
			select {
			case objects <- obj:
			case <-ctx.Done():
				return
			}
		}
	}()
	var first error
	// Drain the whole channel: returning early would leave minio-go's
	// sender goroutine blocked.
	for rerr := range s.client.RemoveObjects(ctx, s.bucket, objects, minio.RemoveObjectsOptions{}) {
		if first == nil {
			first = fmt.Errorf("delete s3://%s/%s: %w", s.bucket, rerr.ObjectName, rerr.Err)
		}
	}
	<-forwarded
	if first == nil {
		first = listErr
	}
	return first
}
