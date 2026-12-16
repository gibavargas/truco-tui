package truco

import (
	"bytes"
	"context"
	"crypto/hkdf"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	randv2 "math/rand/v2"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	defaultEntropyFetchTimeout = 1500 * time.Millisecond
	defaultEntropyCacheTTL     = 60 * time.Second
	maxEntropyResponseBytes    = 64 * 1024
	hkdfEntropyInfo            = "quantum-truco-entropy-mix-v1"
)

// EntropyEndpoints permite sobrescrever URLs e chaves de API (útil em testes).
type EntropyEndpoints struct {
	RandomOrgURL  string
	NISTBeaconURL string
	InmetroURL    string
	DrandURL      string
	CURByURL      string
	ANUURL        string
	ANUAPIKey     string
	OutshiftURL   string
	OutshiftKey   string
}

func defaultEntropyEndpoints() EntropyEndpoints {
	anuKey := strings.TrimSpace(os.Getenv("ANU_QRNG_API_KEY"))
	if anuKey == "" {
		anuKey = strings.TrimSpace(os.Getenv("TRUCO_ANU_API_KEY"))
	}
	outshiftKey := strings.TrimSpace(os.Getenv("OUTSHIFT_QRNG_API_KEY"))
	if outshiftKey == "" {
		outshiftKey = strings.TrimSpace(os.Getenv("TRUCO_OUTSHIFT_API_KEY"))
	}
	return EntropyEndpoints{
		RandomOrgURL:  "https://www.random.org/integers/?num=32&min=0&max=255&col=1&base=16&format=plain&rnd=new",
		NISTBeaconURL: "https://beacon.nist.gov/beacon/2.0/pulse/last",
		InmetroURL:    "https://beacon.inmetro.gov.br/beacon/2.0/pulse/last",
		DrandURL:      "https://api.drand.sh/v2/beacons/quicknet/rounds/latest",
		CURByURL:      "https://random.colorado.edu/api/curbyq/round/latest/result",
		ANUURL:        "https://api.quantumnumbers.anu.edu.au?length=16&type=hex16&size=1",
		ANUAPIKey:     anuKey,
		OutshiftURL:   "https://api.qrng.outshift.com/api/v1/random_numbers",
		OutshiftKey:   outshiftKey,
	}
}

type entropyContribution struct {
	source string
	data   []byte
}

type entropySource struct {
	name  string
	fetch func(ctx context.Context, client *http.Client) ([]byte, error)
}

// EntropyMixer combina CSPRNG local (crypto/rand) com múltiplas APIs físicas e quânticas
// usando HKDF-SHA256 para derivar sementes de 256 bits para math/rand/v2.ChaCha8.
type EntropyMixer struct {
	client       *http.Client
	sources      []entropySource
	fetchTimeout time.Duration
	cacheTTL     time.Duration
	allowInTests bool

	mu          sync.Mutex
	cached      []entropyContribution
	cachedAt    time.Time
	prefetching bool
}

var defaultMixer = NewEntropyMixer(defaultEntropyEndpoints(), nil)

// NewEntropyMixer cria um mixer configurável com as fontes externas habilitadas.
func NewEntropyMixer(ep EntropyEndpoints, client *http.Client) *EntropyMixer {
	if client == nil {
		client = &http.Client{Timeout: defaultEntropyFetchTimeout}
	}
	m := &EntropyMixer{
		client:       client,
		fetchTimeout: defaultEntropyFetchTimeout,
		cacheTTL:     defaultEntropyCacheTTL,
	}
	if ep.RandomOrgURL != "" {
		url := ep.RandomOrgURL
		m.sources = append(m.sources, entropySource{
			name:  "random.org",
			fetch: func(ctx context.Context, c *http.Client) ([]byte, error) { return fetchRandomOrg(ctx, c, url) },
		})
	}
	if ep.DrandURL != "" {
		url := ep.DrandURL
		m.sources = append(m.sources, entropySource{
			name:  "drand",
			fetch: func(ctx context.Context, c *http.Client) ([]byte, error) { return fetchDrand(ctx, c, url) },
		})
	}
	if ep.NISTBeaconURL != "" {
		url := ep.NISTBeaconURL
		m.sources = append(m.sources, entropySource{
			name:  "nist",
			fetch: func(ctx context.Context, c *http.Client) ([]byte, error) { return fetchNISTBeacon(ctx, c, url) },
		})
	}
	if ep.InmetroURL != "" {
		url := ep.InmetroURL
		m.sources = append(m.sources, entropySource{
			name:  "inmetro",
			fetch: func(ctx context.Context, c *http.Client) ([]byte, error) { return fetchNISTBeacon(ctx, c, url) },
		})
	}
	if ep.CURByURL != "" {
		url := ep.CURByURL
		m.sources = append(m.sources, entropySource{
			name:  "curby",
			fetch: func(ctx context.Context, c *http.Client) ([]byte, error) { return fetchCURBy(ctx, c, url) },
		})
	}
	if ep.ANUURL != "" && ep.ANUAPIKey != "" {
		url, key := ep.ANUURL, ep.ANUAPIKey
		m.sources = append(m.sources, entropySource{
			name:  "anu-qrng",
			fetch: func(ctx context.Context, c *http.Client) ([]byte, error) { return fetchANUQRNG(ctx, c, url, key) },
		})
	}
	if ep.OutshiftURL != "" && ep.OutshiftKey != "" {
		url, key := ep.OutshiftURL, ep.OutshiftKey
		m.sources = append(m.sources, entropySource{
			name:  "outshift-qrng",
			fetch: func(ctx context.Context, c *http.Client) ([]byte, error) { return fetchOutshiftQRNG(ctx, c, url, key) },
		})
	}
	return m
}

func (m *EntropyMixer) networkAllowed() bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TRUCO_OFFLINE_RNG")), "1") ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("TRUCO_OFFLINE_RNG")), "true") {
		return false
	}
	if testing.Testing() && !m.allowInTests {
		return false
	}
	return len(m.sources) > 0
}

// NewMixedRNG gera um *randv2.Rand baseado em ChaCha8 semeado via HKDF-SHA256
// combinando crypto/rand local com entropia externa (quando disponível).
func (m *EntropyMixer) NewMixedRNG(ctx context.Context) (*randv2.Rand, []string, error) {
	seed, used, err := m.MixSeed(ctx)
	if err != nil {
		return nil, nil, err
	}
	return randv2.New(randv2.NewChaCha8(seed)), used, nil
}

// MixSeed deriva 32 bytes de semente via HKDF-SHA256(local crypto/rand || external entropy).
// Mesmo que todas as APIs externas falhem ou sejam públicas, o resultado mantém segurança
// criptográfica de 256 bits garantida pelo CSPRNG do sistema operacional.
func (m *EntropyMixer) MixSeed(ctx context.Context) ([32]byte, []string, error) {
	var seed [32]byte
	localIKM := make([]byte, 32)
	if _, err := cryptorand.Read(localIKM); err != nil {
		return seed, nil, err
	}
	salt := make([]byte, 32)
	if _, err := cryptorand.Read(salt); err != nil {
		return seed, nil, err
	}

	var contribs []entropyContribution
	if m.networkAllowed() {
		contribs = m.takeCachedOrFetch(ctx)
	}

	ikm := make([]byte, 0, len(localIKM)+len(contribs)*48)
	ikm = append(ikm, localIKM...)

	used := make([]string, 0, len(contribs)+1)
	used = append(used, "crypto/rand")
	for _, c := range contribs {
		if len(c.data) == 0 {
			continue
		}
		used = append(used, c.source)
		// Enquadra cada fonte com seu nome e tamanho antes do HKDF.
		var lenBuf [4]byte
		binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(c.data)))
		ikm = append(ikm, c.source...)
		ikm = append(ikm, lenBuf[:]...)
		ikm = append(ikm, c.data...)
	}

	derived, err := hkdf.Key(sha256.New, ikm, salt, hkdfEntropyInfo, 32)
	if err != nil {
		return seed, nil, err
	}
	copy(seed[:], derived)
	return seed, used, nil
}

func (m *EntropyMixer) takeCachedOrFetch(ctx context.Context) []entropyContribution {
	m.mu.Lock()
	if len(m.cached) > 0 && time.Since(m.cachedAt) <= m.cacheTTL {
		out := m.cached
		m.cached = nil
		m.mu.Unlock()
		m.PrefetchAsync()
		return out
	}
	m.mu.Unlock()

	contribs := m.fetchAll(ctx)
	m.PrefetchAsync()
	return contribs
}

// PrefetchAsync coleta entropia externa em segundo plano para a próxima mão sem bloquear o jogo.
func (m *EntropyMixer) PrefetchAsync() {
	if !m.networkAllowed() {
		return
	}
	m.mu.Lock()
	if m.prefetching || (len(m.cached) > 0 && time.Since(m.cachedAt) <= m.cacheTTL) {
		m.mu.Unlock()
		return
	}
	m.prefetching = true
	m.mu.Unlock()

	go func() {
		defer func() {
			m.mu.Lock()
			m.prefetching = false
			m.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), m.fetchTimeout)
		defer cancel()
		contribs := m.fetchAll(ctx)
		if len(contribs) == 0 {
			return
		}
		m.mu.Lock()
		m.cached = contribs
		m.cachedAt = time.Now()
		m.mu.Unlock()
	}()
}

func (m *EntropyMixer) fetchAll(ctx context.Context) []entropyContribution {
	if len(m.sources) == 0 {
		return nil
	}
	fetchCtx, cancel := context.WithTimeout(ctx, m.fetchTimeout)
	defer cancel()

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		results = make([]entropyContribution, 0, len(m.sources))
	)
	for _, src := range m.sources {
		wg.Add(1)
		go func(s entropySource) {
			defer wg.Done()
			data, err := s.fetch(fetchCtx, m.client)
			if err != nil || len(data) == 0 {
				return
			}
			mu.Lock()
			results = append(results, entropyContribution{source: s.name, data: data})
			mu.Unlock()
		}(src)
	}
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		return results[i].source < results[j].source
	})
	return results
}

func doGetBytes(ctx context.Context, client *http.Client, url string, headers map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, text/plain;q=0.9")
	req.Header.Set("User-Agent", "quantum-truco-entropy/1.0")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("http status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxEntropyResponseBytes))
}

func fetchRandomOrg(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	body, err := doGetBytes(ctx, client, url, nil)
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(string(body))
	if len(fields) == 0 {
		return nil, errors.New("random.org returned empty body")
	}
	out := make([]byte, 0, len(fields))
	for _, f := range fields {
		v, err := strconv.ParseUint(f, 16, 8)
		if err != nil {
			return nil, fmt.Errorf("random.org invalid hex byte %q: %w", f, err)
		}
		out = append(out, byte(v))
	}
	return out, nil
}

func fetchDrand(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	body, err := doGetBytes(ctx, client, url, nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Randomness string `json:"randomness"`
		Signature  string `json:"signature"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	if payload.Randomness == "" {
		return nil, errors.New("drand missing randomness")
	}
	return hex.DecodeString(strings.TrimSpace(payload.Randomness))
}

func fetchNISTBeacon(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	body, err := doGetBytes(ctx, client, url, nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Pulse struct {
			OutputValue      string `json:"outputValue"`
			LocalRandomValue string `json:"localRandomValue"`
		} `json:"pulse"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	hexStr := strings.TrimSpace(payload.Pulse.OutputValue)
	if hexStr == "" {
		hexStr = strings.TrimSpace(payload.Pulse.LocalRandomValue)
	}
	if hexStr == "" {
		return nil, errors.New("nist beacon missing pulse value")
	}
	return hex.DecodeString(hexStr)
}

func fetchCURBy(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	body, err := doGetBytes(ctx, client, url, nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Stage      string          `json:"stage"`
		Randomness json.RawMessage `json:"randomness"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	if len(payload.Randomness) == 0 || string(payload.Randomness) == "null" {
		return nil, errors.New("curby missing randomness")
	}

	// Suporta string hex/base64 direta ou DAG-JSON {"/":{"bytes":"<base64>"}}.
	var strVal string
	if err := json.Unmarshal(payload.Randomness, &strVal); err == nil && strVal != "" {
		if b, err := hex.DecodeString(strings.TrimSpace(strVal)); err == nil && len(b) > 0 {
			return b, nil
		}
		if b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(strVal)); err == nil && len(b) > 0 {
			return b, nil
		}
		sum := sha256.Sum256([]byte(strVal))
		return sum[:], nil
	}

	var dagBytes struct {
		Link struct {
			Bytes string `json:"bytes"`
		} `json:"/"`
	}
	if err := json.Unmarshal(payload.Randomness, &dagBytes); err == nil && dagBytes.Link.Bytes != "" {
		if b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(dagBytes.Link.Bytes)); err == nil && len(b) > 0 {
			return b, nil
		}
		if b, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(dagBytes.Link.Bytes)); err == nil && len(b) > 0 {
			return b, nil
		}
	}

	sum := sha256.Sum256(payload.Randomness)
	return sum[:], nil
}

func fetchANUQRNG(ctx context.Context, client *http.Client, url, apiKey string) ([]byte, error) {
	body, err := doGetBytes(ctx, client, url, map[string]string{"x-api-key": apiKey})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Success bool     `json:"success"`
		Data    []string `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	if !payload.Success || len(payload.Data) == 0 {
		return nil, errors.New("anu qrng unsuccessful or empty")
	}
	out := make([]byte, 0, len(payload.Data)*2)
	for _, item := range payload.Data {
		b, err := hex.DecodeString(strings.TrimSpace(item))
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	return out, nil
}

func fetchOutshiftQRNG(ctx context.Context, client *http.Client, url, apiKey string) ([]byte, error) {
	reqBody := []byte(`{"encoding":"raw","format":"hexadecimal","bits_per_block":8,"number_of_blocks":32}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-id-api-key", apiKey)
	req.Header.Set("User-Agent", "quantum-truco-entropy/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("http status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxEntropyResponseBytes))
	if err != nil {
		return nil, err
	}

	var payload struct {
		RandomNumbers []struct {
			Hexadecimal string `json:"hexadecimal"`
		} `json:"random_numbers"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	if len(payload.RandomNumbers) == 0 {
		return nil, errors.New("outshift qrng empty")
	}
	out := make([]byte, 0, len(payload.RandomNumbers))
	for _, item := range payload.RandomNumbers {
		b, err := hex.DecodeString(strings.TrimSpace(item.Hexadecimal))
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	return out, nil
}
