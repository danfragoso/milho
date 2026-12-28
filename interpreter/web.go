package interpreter

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danfragoso/milho/mir"
	"github.com/oschwald/maxminddb-golang"
)

// rawString builds a string expression without running escape processing on
// it, so data coming from the outside world (decoded forms, HTTP bodies,
// database records) is kept byte for byte.
func rawString(s string) *mir.StringExpression {
	return &mir.StringExpression{Val: s}
}

func evalString(name string, param mir.Expression, session *mir.Session) (string, error) {
	expr, err := evaluate(param, session)
	if err != nil {
		return "", err
	}
	if expr.Type() != mir.StringExpr {
		return "", fmt.Errorf("%s: expected a string, got %s", name, expr.Type())
	}
	return expr.(*mir.StringExpression).Val, nil
}

// __urlDecode decodes a URL-encoded (form or query) value. "+" becomes a
// space. Invalid escapes are left as they are instead of failing.
// url-decode (str:String) -> String
func __urlDecode(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("url-decode: expected 1 parameter, got %d", len(params))
	}
	s, err := evalString("url-decode", params[0], session)
	if err != nil {
		return nil, err
	}
	decoded, err := url.QueryUnescape(s)
	if err != nil {
		decoded = strings.ReplaceAll(s, "+", " ")
	}
	return rawString(decoded), nil
}

// url-encode (str:String) -> String
func __urlEncode(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("url-encode: expected 1 parameter, got %d", len(params))
	}
	s, err := evalString("url-encode", params[0], session)
	if err != nil {
		return nil, err
	}
	return rawString(url.QueryEscape(s)), nil
}

// __randomToken returns n bytes from crypto/rand as hex, for session ids,
// OAuth state and anything else that must not be guessable.
// random-token (bytes:Number) -> String
func __randomToken(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("random-token: expected 1 parameter, got %d", len(params))
	}
	n, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}
	if n.Type() != mir.NumberExpr {
		return nil, fmt.Errorf("random-token: expected a number, got %s", n.Type())
	}
	size := int(n.(*mir.NumberExpression).Numerator)
	if size < 1 || size > 1024 {
		return nil, fmt.Errorf("random-token: size must be between 1 and 1024")
	}
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("random-token: %s", err)
	}
	return rawString(hex.EncodeToString(buf)), nil
}

var httpClient = &http.Client{Timeout: 15 * time.Second}

const httpFetchMaxBody = 4 << 20

// __httpFetch makes an outbound HTTP request.
// http-fetch (method:String url:String ?body:String ?headerName:String headerValue:String ...) -> Map
// The result map has "status" (Number) and "body" (String); a network error
// yields status 0 and the error text as the body.
func __httpFetch(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) < 2 || (len(params) > 3 && (len(params)-3)%2 != 0) {
		return nil, fmt.Errorf("http-fetch: expected method, url, optional body and header name/value pairs")
	}
	args := make([]string, len(params))
	for i, p := range params {
		s, err := evalString("http-fetch", p, session)
		if err != nil {
			return nil, err
		}
		args[i] = s
	}

	var body io.Reader
	if len(args) > 2 && args[2] != "" {
		body = strings.NewReader(args[2])
	}
	req, err := http.NewRequest(strings.ToUpper(args[0]), args[1], body)
	if err != nil {
		return nil, fmt.Errorf("http-fetch: %s", err)
	}
	for i := 3; i+1 < len(args); i += 2 {
		req.Header.Set(args[i], args[i+1])
	}

	status := 0
	respBody := ""
	resp, err := httpClient.Do(req)
	if err != nil {
		respBody = err.Error()
	} else {
		defer resp.Body.Close()
		status = resp.StatusCode
		data, err := io.ReadAll(io.LimitReader(resp.Body, httpFetchMaxBody))
		if err != nil {
			status = 0
			respBody = err.Error()
		} else {
			respBody = string(data)
		}
	}

	statusExpr, _ := mir.CreateNumberExpression(int64(status), 1)
	return mir.CreateMapExpression(map[string]mir.Expression{
		"status": statusExpr,
		"body":   rawString(respBody),
	})
}

var geoipReaders sync.Map // path -> *maxminddb.Reader

type geoipRecord struct {
	Country struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
	Subdivisions []struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
}

func geoipReader(path string) (*maxminddb.Reader, error) {
	if r, ok := geoipReaders.Load(path); ok {
		return r.(*maxminddb.Reader), nil
	}
	r, err := maxminddb.Open(path)
	if err != nil {
		return nil, err
	}
	actual, loaded := geoipReaders.LoadOrStore(path, r)
	if loaded {
		r.Close()
	}
	return actual.(*maxminddb.Reader), nil
}

// __geoipLookup looks an IP up in a MaxMind-format (.mmdb) city database,
// such as MaxMind GeoLite2-City or DB-IP City Lite. The database is opened
// once per path and kept open.
// geoip-lookup (dbPath:String ip:String) -> Map | Nil
// The map has "country" (ISO code), "country_name", "region" and "city";
// missing parts are "". Nil when the IP is invalid or not in the database.
func __geoipLookup(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 2 {
		return nil, fmt.Errorf("geoip-lookup: expected 2 parameters (db path, ip), got %d", len(params))
	}
	path, err := evalString("geoip-lookup", params[0], session)
	if err != nil {
		return nil, err
	}
	ipStr, err := evalString("geoip-lookup", params[1], session)
	if err != nil {
		return nil, err
	}

	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return mir.CreateNilExpression()
	}
	reader, err := geoipReader(path)
	if err != nil {
		return nil, fmt.Errorf("geoip-lookup: %s", err)
	}

	var rec geoipRecord
	offset, err := reader.LookupOffset(ip)
	if err != nil {
		return nil, fmt.Errorf("geoip-lookup: %s", err)
	}
	if offset == maxminddb.NotFound {
		return mir.CreateNilExpression()
	}
	if err := reader.Decode(offset, &rec); err != nil {
		return nil, fmt.Errorf("geoip-lookup: %s", err)
	}

	region := ""
	if len(rec.Subdivisions) > 0 {
		region = rec.Subdivisions[0].Names["en"]
	}
	return mir.CreateMapExpression(map[string]mir.Expression{
		"country":      rawString(rec.Country.ISOCode),
		"country_name": rawString(rec.Country.Names["en"]),
		"region":       rawString(region),
		"city":         rawString(rec.City.Names["en"]),
	})
}

// hmac-sha256 (key:String message:String) -> String (hex)
func __hmacSha256(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 2 {
		return nil, fmt.Errorf("hmac-sha256: expected 2 parameters (key, message), got %d", len(params))
	}
	key, err := evalString("hmac-sha256", params[0], session)
	if err != nil {
		return nil, err
	}
	msg, err := evalString("hmac-sha256", params[1], session)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(msg))
	return rawString(hex.EncodeToString(mac.Sum(nil))), nil
}

// secure-equal compares two strings in constant time, for MACs and tokens.
// secure-equal (a:String b:String) -> Boolean
func __secureEqual(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 2 {
		return nil, fmt.Errorf("secure-equal: expected 2 parameters, got %d", len(params))
	}
	a, err := evalString("secure-equal", params[0], session)
	if err != nil {
		return nil, err
	}
	b, err := evalString("secure-equal", params[1], session)
	if err != nil {
		return nil, err
	}
	return mir.CreateBooleanExpression(subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1)
}

// to-number parses a base-10 integer, Nil if it is not one.
// to-number (str:String) -> Number|Nil
func __toNumber(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("to-number: expected 1 parameter, got %d", len(params))
	}
	s, err := evalString("to-number", params[0], session)
	if err != nil {
		return nil, err
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return mir.CreateNilExpression()
	}
	return mir.CreateNumberExpression(n, 1)
}
