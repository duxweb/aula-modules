package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/storage"
	"github.com/duxweb/runa/storage/s3"
)

const UploadSettingKey = "system.upload"

type UploadSettings struct {
	Storage    string        `json:"storage"`
	Mode       string        `json:"mode"`
	MaxSize    int64         `json:"max_size"`
	Extensions ExtensionList `json:"extensions"`
}

// ExtensionList is the file extensions uploads accept, written as a JSON list.
// It also reads the comma-separated text older settings were saved as.
type ExtensionList []string

func (list *ExtensionList) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*list = nil
		for _, part := range strings.Split(text, ",") {
			if part = strings.TrimSpace(part); part != "" {
				*list = append(*list, part)
			}
		}
		return nil
	}
	var items []string
	if err := json.Unmarshal(data, &items); err != nil {
		return err
	}
	*list = items
	return nil
}

func DefaultUploadSettings() UploadSettings {
	return UploadSettings{Storage: "public", Mode: "backend", MaxSize: 10, Extensions: ExtensionList{"jpg", "jpeg", "png", "gif", "webp", "pdf", "txt", "csv", "docx", "xlsx", "pptx", "zip", "bin"}}
}

type StorageInput struct {
	Title        string `json:"title"`
	Name         string `json:"name"`
	Driver       string `json:"driver"`
	Root         string `json:"root"`
	Prefix       string `json:"prefix"`
	URL          string `json:"url"`
	Bucket       string `json:"bucket"`
	Region       string `json:"region"`
	Endpoint     string `json:"endpoint"`
	PathStyle    bool   `json:"path_style"`
	Enabled      *bool  `json:"enabled"`
	AccessKey    string `json:"access_key"`
	SecretKey    string `json:"secret_key"`
	SessionToken string `json:"session_token"`
}

type StorageService struct {
	DB                    *oro.DB
	Registry              *storage.Registry
	Root                  string
	Partition             aula.PartitionFunc
	AllowPrivateEndpoints bool
}

var storageName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
var fileExtension = regexp.MustCompile(`^[a-z0-9]{1,12}$`)
var safePartitionName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func safePartitionDir(partition string) string {
	if safePartitionName.MatchString(partition) {
		return partition
	}
	sum := sha256.Sum256([]byte(partition))
	return "_p-" + hex.EncodeToString(sum[:16])
}

func (svc *StorageService) partitionKey(ctx context.Context) string {
	if svc == nil || svc.Partition == nil {
		return ""
	}
	return svc.Partition(ctx)
}

func (svc *StorageService) Settings(ctx context.Context) (UploadSettings, error) {
	return svc.settings(ctx, DefaultUploadSettings())
}

func (svc *StorageService) PrivateFileSettings(ctx context.Context) (UploadSettings, error) {
	value := DefaultUploadSettings()
	value.Extensions = append(value.Extensions, "mp4", "webm", "mp3", "wav")
	return svc.settings(ctx, value)
}

func (svc *StorageService) settings(ctx context.Context, value UploadSettings) (UploadSettings, error) {
	row, err := svc.DB.Use[model.Setting]().Where("Key", UploadSettingKey).First(ctx)
	if err != nil {
		return value, err
	}
	if row != nil {
		if err := json.Unmarshal([]byte(row.Value), &value); err != nil {
			return value, fmt.Errorf("invalid upload settings: %w", err)
		}
	}
	return value, nil
}

func (svc *StorageService) ValidateSettings(ctx context.Context, value *UploadSettings) error {
	if value.Mode != "backend" && value.Mode != "direct" {
		return errors.New("upload mode must be backend or direct")
	}
	if value.MaxSize < 1 || value.MaxSize > 100 {
		return errors.New("upload size must be between 1 and 100 MiB")
	}
	seen := map[string]bool{}
	cleaned := make(ExtensionList, 0, len(value.Extensions))
	for _, extension := range value.Extensions {
		extension = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(extension)), ".")
		if !fileExtension.MatchString(extension) {
			return errors.New("upload extensions must be file extensions such as jpg or pdf")
		}
		if !seen[extension] {
			cleaned = append(cleaned, extension)
			seen[extension] = true
		}
	}
	if len(cleaned) == 0 {
		return errors.New("add at least one upload extension")
	}
	value.Extensions = cleaned
	_, item, err := svc.Disk(ctx, value.Storage, true)
	if err != nil {
		return err
	}
	if value.Mode == "direct" && (item == nil || item.Driver != "s3") {
		return errors.New("direct uploads require an enabled S3 storage")
	}
	return nil
}

func (svc *StorageService) SaveSettings(ctx context.Context, value UploadSettings) error {
	if err := svc.ValidateSettings(ctx, &value); err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = svc.DB.Use[model.Setting]().Upsert(ctx, &model.Setting{Key: UploadSettingKey, Value: string(data)}, oro.ConflictBy("Key").Update("Value"))
	return err
}

func (svc *StorageService) Save(ctx context.Context, id uint64, input StorageInput) (*model.Storage, error) {
	item := &model.Storage{Enabled: true}
	if id != 0 {
		var err error
		item, err = svc.DB.Use[model.Storage]().Where("ID", id).First(ctx)
		if err != nil || item == nil {
			return nil, errors.Join(err, errors.New("storage not found"))
		}
	}
	previous := *item
	item.Title, item.Name, item.Driver = strings.TrimSpace(input.Title), strings.TrimSpace(input.Name), input.Driver
	item.Root, item.Prefix, item.URL = strings.TrimSpace(input.Root), strings.Trim(input.Prefix, "/"), strings.TrimRight(input.URL, "/")
	item.Bucket, item.Region, item.Endpoint, item.PathStyle = input.Bucket, input.Region, strings.TrimRight(input.Endpoint, "/"), input.PathStyle
	if input.Enabled != nil {
		item.Enabled = *input.Enabled
	}
	if item.Title == "" || len(item.Title) > 128 || !storageName.MatchString(item.Name) {
		return nil, errors.New("storage requires a title and a lowercase name of at most 64 characters")
	}
	for _, reserved := range []string{"public", "private", "local", "cloud"} {
		if item.Name == reserved {
			return nil, errors.New("storage name is reserved by the application")
		}
	}
	if item.Driver != "local" && item.Driver != "s3" {
		return nil, errors.New("storage driver must be local or s3")
	}
	if item.Prefix != "" && (!fs.ValidPath(item.Prefix) || strings.Contains(item.Prefix, `\`)) {
		return nil, errors.New("storage prefix must be a relative object path")
	}
	if err := httpURL(item.URL); err != nil {
		return nil, err
	}
	part := svc.partitionKey(ctx)
	if err := validateStorageEndpoint(ctx, item.Endpoint, part != "", svc.AllowPrivateEndpoints); err != nil {
		return nil, err
	}
	if item.Driver == "local" {
		if item.Root == "" {
			item.Root = "storage/disks/" + item.Name
		}
		cleanRoot, err := validateLocalStorageRoot(item.Root, part != "")
		if err != nil {
			return nil, err
		}
		item.Root = cleanRoot
		item.Bucket, item.Region, item.Endpoint, item.PathStyle = "", "", "", false
		item.AccessKey, item.SecretKey, item.SessionToken = "", "", ""
	} else {
		item.Root = ""
		if item.Bucket == "" || (item.Region == "" && item.Endpoint == "") {
			return nil, errors.New("S3 storage requires a bucket and a region or endpoint")
		}
		item.AccessKey, item.SecretKey, item.SessionToken = input.AccessKey, input.SecretKey, input.SessionToken
		if item.AccessKey == "" || item.SecretKey == "" {
			return nil, errors.New("S3 access key and secret key are required")
		}
	}
	if id == 0 {
		return svc.DB.Use[model.Storage]().Create(ctx, item)
	}
	if previous.Name != item.Name || previous.Driver != item.Driver || previous.Root != item.Root || previous.Prefix != item.Prefix || previous.Bucket != item.Bucket || previous.Endpoint != item.Endpoint || previous.Region != item.Region || previous.PathStyle != item.PathStyle {
		return nil, errors.New("storage name, driver and object location cannot change; create another storage instead")
	}
	settings, err := svc.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if !item.Enabled && settings.Storage == item.Name {
		return nil, errors.New("select another default storage before disabling this storage")
	}
	_, err = svc.DB.Use[model.Storage]().Where("ID", id).Update(ctx, oro.Map{"Title": item.Title, "URL": item.URL, "Region": item.Region, "Endpoint": item.Endpoint, "PathStyle": item.PathStyle, "Enabled": item.Enabled, "AccessKey": item.AccessKey, "SecretKey": item.SecretKey, "SessionToken": item.SessionToken})
	return item, err
}

func (svc *StorageService) Delete(ctx context.Context, id uint64) error {
	item, err := svc.DB.Use[model.Storage]().Where("ID", id).First(ctx)
	if err != nil || item == nil {
		return errors.Join(err, errors.New("storage not found"))
	}
	settings, err := svc.Settings(ctx)
	if err != nil {
		return err
	}
	if settings.Storage == item.Name {
		return errors.New("select another default storage before deleting this storage")
	}
	completed, err := svc.DB.Use[model.UploadedFile]().Where("Storage", item.Name).Where("Completed", true).Count(ctx)
	if err != nil {
		return err
	}
	active, err := svc.DB.Use[model.UploadedFile]().Where("Storage", item.Name).Where("Completed", false).Where("ExpiresAt", ">=", time.Now().Unix()).Count(ctx)
	if err != nil {
		return err
	}
	if completed > 0 || active > 0 {
		return errors.New("storage is referenced by uploaded files or active upload tickets")
	}
	_, err = svc.DB.Use[model.Storage]().Where("ID", id).Delete(ctx)
	return err
}

// Disk resolves current database settings for each operation, including other instances.
// The built-in public disk preserves existing project storage customization.
func (svc *StorageService) Disk(ctx context.Context, name string, writing bool) (storage.Disk, *model.Storage, error) {
	if name == "public" {
		disk, err := svc.Registry.Of(storage.DiskPublic)
		return disk, nil, err
	}
	item, err := svc.DB.Use[model.Storage]().Where("Name", name).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	if item == nil || (writing && !item.Enabled) {
		return nil, nil, errors.New("storage not found or disabled")
	}
	disk, err := svc.ConfiguredDiskContext(ctx, item)
	return disk, item, err
}

// ConfiguredDisk opens an already resolved storage definition for the default partition.
func (svc *StorageService) ConfiguredDisk(item *model.Storage) (storage.Disk, error) {
	return svc.ConfiguredDiskContext(context.Background(), item)
}

// ConfiguredDiskContext opens an already resolved storage definition scoped to ctx's partition.
func (svc *StorageService) ConfiguredDiskContext(ctx context.Context, item *model.Storage) (storage.Disk, error) {
	part := svc.partitionKey(ctx)
	var driver storage.Driver
	if item.Driver == "local" {
		cleanRoot, err := validateLocalStorageRoot(item.Root, part != "")
		if err != nil {
			return nil, err
		}
		root := cleanRoot
		if part != "" {
			base := filepath.Join(svc.Root, "storage", "partitions", safePartitionDir(part))
			root = filepath.Join(base, cleanRoot)
			if rel, err := filepath.Rel(base, root); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return nil, errors.New("storage root escapes the partition directory")
			}
		} else if !filepath.IsAbs(root) {
			root = filepath.Join(svc.Root, root)
		}
		driver = storage.LocalDriver(storage.Root(root))
	} else {
		if err := validateStorageEndpoint(ctx, item.Endpoint, part != "", svc.AllowPrivateEndpoints); err != nil {
			return nil, err
		}
		opts := []s3.Option{
			s3.Bucket(item.Bucket),
			s3.Region(item.Region),
			s3.Endpoint(item.Endpoint),
			s3.PathStyle(item.PathStyle),
			s3.Credentials(item.AccessKey, item.SecretKey, item.SessionToken),
		}
		if part != "" && !svc.AllowPrivateEndpoints {
			opts = append(opts, s3.Client(newSafePartitionedS3Client(item)))
		}
		driver = s3.Driver(opts...)
	}
	registry := storage.New()
	registry.RegisterDriver("configured", driver)
	registry.Disk("configured", storage.Use("configured"), storage.Prefix(item.Prefix), storage.Public())
	return registry.Of("configured")
}

func validateLocalStorageRoot(raw string, partitioned bool) (string, error) {
	if strings.Contains(raw, `\`) || strings.ContainsRune(raw, 0) {
		return "", errors.New("storage root contains invalid path characters")
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", errors.New("storage root must not contain parent directory traversal")
		}
	}
	cleaned := filepath.Clean(raw)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", errors.New("storage root must not contain parent directory traversal")
	}
	if partitioned && filepath.IsAbs(cleaned) {
		return "", errors.New("partitioned storage root must be a relative path")
	}
	return cleaned, nil
}

var (
	cloudMetadataAddr = netip.MustParseAddr("169.254.169.254")
	privatePrefixes   = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("::/128"),
		netip.MustParsePrefix("::1/128"),
		netip.MustParsePrefix("64:ff9b::/96"),
		netip.MustParsePrefix("64:ff9b:1::/48"),
		netip.MustParsePrefix("fc00::/7"),
		netip.MustParsePrefix("fe80::/10"),
	}
)

func isForbiddenPartitionedHost(host string) bool {
	return host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal")
}

func newSafePartitionedHTTPClient() *http.Client {
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		transport = base.Clone()
	} else {
		transport = &http.Transport{}
	}
	transport.Proxy = nil
	transport.DialContext = safePartitionedDialContext
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("storage endpoint exceeded redirect limit")
			}
			return validateStorageEndpoint(req.Context(), req.URL.String(), true, false)
		},
	}
}

func safePartitionedDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if isForbiddenPartitionedHost(host) {
		return nil, errors.New("storage endpoint host is not allowed")
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		if isBlockedStorageIP(ip, true) {
			return nil, errors.New("storage endpoint IP address is not allowed")
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(addrs) == 0 {
		return nil, errors.New("storage endpoint host could not be resolved")
	}
	validated := make([]netip.Addr, 0, len(addrs))
	for _, resolved := range addrs {
		ip, ok := netip.AddrFromSlice(resolved.IP)
		if !ok {
			continue
		}
		ip = ip.Unmap()
		if isBlockedStorageIP(ip, true) {
			return nil, errors.New("storage endpoint resolves to a forbidden IP address")
		}
		validated = append(validated, ip)
	}
	if len(validated) == 0 {
		return nil, errors.New("storage endpoint host could not be resolved")
	}
	var lastErr error
	for _, ip := range validated {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func newSafePartitionedS3Client(item *model.Storage) *awss3.Client {
	region := item.Region
	if region == "" && item.Endpoint != "" {
		region = "auto"
	}
	cfg := aws.Config{
		Region:     region,
		HTTPClient: newSafePartitionedHTTPClient(),
	}
	if item.Endpoint != "" {
		cfg.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
	}
	if item.AccessKey != "" || item.SecretKey != "" || item.SessionToken != "" {
		cfg.Credentials = credentials.NewStaticCredentialsProvider(item.AccessKey, item.SecretKey, item.SessionToken)
	}
	return awss3.NewFromConfig(cfg, func(options *awss3.Options) {
		if item.Endpoint != "" {
			options.BaseEndpoint = aws.String(strings.TrimRight(item.Endpoint, "/"))
		}
		options.UsePathStyle = item.PathStyle
	})
}

func isBlockedStorageIP(ip netip.Addr, partitioned bool) bool {
	ip = ip.Unmap()
	if !partitioned {
		return ip == cloudMetadataAddr
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	for _, p := range privatePrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func validateStorageEndpoint(ctx context.Context, raw string, partitioned, allowPrivate bool) error {
	if err := httpURL(raw); err != nil {
		return err
	}
	if raw == "" || allowPrivate {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return err
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" {
		return errors.New("storage endpoint must include a host")
	}
	if partitioned && isForbiddenPartitionedHost(host) {
		return errors.New("storage endpoint host is not allowed")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if isBlockedStorageIP(addr, partitioned) {
			return errors.New("storage endpoint IP address is not allowed")
		}
		return nil
	}
	if !partitioned {
		return nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return errors.New("storage endpoint host could not be resolved")
	}
	for _, resolved := range addrs {
		if addr, ok := netip.AddrFromSlice(resolved.IP); ok && isBlockedStorageIP(addr, true) {
			return errors.New("storage endpoint resolves to a forbidden IP address")
		}
	}
	return nil
}

func httpURL(value string) error {
	if value == "" {
		return nil
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("storage URLs must be absolute HTTP(S) URLs without credentials, query or fragment")
	}
	return nil
}
