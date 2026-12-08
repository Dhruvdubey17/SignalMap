package reading

import (
	"net/netip"
	"reflect"
	"slices"
	"testing"
	"time"
	"uuid"
)

var (
	now    = time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)
	device = "0b7e4c2a-5f1d-4c3e-9a8b-2d6f1e0c4b9a"
	phone  = netip.MustParseAddr("155.33.17.4")
)

func validRequest() Request {
	return Request{
		Token:      "c0ffee",
		DeviceID:   device,
		MeasuredAt: now.Add(-30 * time.Second),
		Lat:        42.33842,
		Lon:        -71.08803,
		AccuracyM:  12,
		Floor:      new(2),
		Signal:     new(71),
		Platform:   "android",
		Network:    "wifi",
	}
}

func validSession() *Session {
	return &Session{
		DeviceID:     uuid.MustParse(device),
		ExpiresAt:    now.Add(5 * time.Minute),
		Pings:        5,
		ProofOK:      true,
		Uploaded:     true,
		DownloadMbps: 312.4,
		UploadMbps:   188,
		LatencyMs:    9.1,
	}
}

func TestAValidReadingPasses(t *testing.T) {
	got, reasons := Check(validRequest(), validSession(), phone, nil, now)
	if len(reasons) > 0 {
		t.Fatalf("reasons = %v, want none", reasons)
	}
	want := Reading{
		DeviceID:     uuid.MustParse(device),
		MeasuredAt:   now.Add(-30 * time.Second),
		Lat:          42.33842,
		Lon:          -71.08803,
		AccuracyM:    12,
		Floor:        new(2),
		Signal:       new(71),
		Platform:     "android",
		DownloadMbps: 312.4,
		UploadMbps:   188,
		LatencyMs:    9.1,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reading = %+v, want %+v", got, want)
	}
}

// checkReasons runs Check on the request and session and compares the reasons.
func checkReasons(t *testing.T, req Request, s *Session, want []string) {
	t.Helper()
	_, got := Check(req, s, phone, nil, now)
	if !slices.Equal(got, want) {
		t.Errorf("reasons = %v, want %v", got, want)
	}
}

func TestAReadingFromTheFutureIsRejected(t *testing.T) {
	tests := []struct {
		ahead time.Duration
		want  []string
	}{
		{time.Minute, nil},
		{time.Minute + time.Second, []string{"future"}},
		{time.Hour, []string{"future"}},
	}
	for _, tt := range tests {
		req := validRequest()
		req.MeasuredAt = now.Add(tt.ahead)
		checkReasons(t, req, validSession(), tt.want)
	}
}

func TestAReadingOlderThanTenMinutesIsRejected(t *testing.T) {
	tests := []struct {
		age  time.Duration
		want []string
	}{
		{10 * time.Minute, nil},
		{10*time.Minute + time.Second, []string{"stale"}},
		{24 * time.Hour, []string{"stale"}},
	}
	for _, tt := range tests {
		req := validRequest()
		req.MeasuredAt = now.Add(-tt.age)
		checkReasons(t, req, validSession(), tt.want)
	}
}

func TestAccuracyWorseThan40mIsRejected(t *testing.T) {
	tests := []struct {
		accuracy float64
		want     []string
	}{
		{40, nil},
		{0.5, nil},
		{40.5, []string{"poor_accuracy"}},
		{0, []string{"poor_accuracy"}},
		{-3, []string{"poor_accuracy"}},
	}
	for _, tt := range tests {
		req := validRequest()
		req.AccuracyM = tt.accuracy
		checkReasons(t, req, validSession(), tt.want)
	}
}

func TestSignalIsOptionalOnAndroidAndForbiddenOnIOS(t *testing.T) {
	tests := []struct {
		platform string
		signal   *int
		want     []string
	}{
		{"android", nil, nil},
		{"android", new(0), nil},
		{"android", new(100), nil},
		{"android", new(101), []string{"bad_signal"}},
		{"android", new(-1), []string{"bad_signal"}},
		{"ios", nil, nil},
		{"ios", new(0), []string{"bad_signal"}},
		{"ios", new(60), []string{"bad_signal"}},
	}
	for _, tt := range tests {
		req := validRequest()
		req.Platform = tt.platform
		req.Signal = tt.signal
		checkReasons(t, req, validSession(), tt.want)
	}
}

func TestAFloorOutsideMinusTwoToThirtyIsRejected(t *testing.T) {
	tests := []struct {
		floor *int
		want  []string
	}{
		{nil, nil},
		{new(-2), nil},
		{new(1), nil},
		{new(30), nil},
		{new(-3), []string{"bad_floor_value"}},
		{new(31), []string{"bad_floor_value"}},
	}
	for _, tt := range tests {
		req := validRequest()
		req.Floor = tt.floor
		checkReasons(t, req, validSession(), tt.want)
	}
}

func TestCellularReadingsAreRejected(t *testing.T) {
	tests := []struct {
		network string
		want    []string
	}{
		{"wifi", nil},
		{"cellular", []string{"not_wifi"}},
		{"", []string{"not_wifi"}},
	}
	for _, tt := range tests {
		req := validRequest()
		req.Network = tt.network
		checkReasons(t, req, validSession(), tt.want)
	}
}

func TestAnIncompleteTestIsRejected(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Session)
		want   []string
	}{
		{"three pings are enough", func(s *Session) { s.Pings = 3 }, nil},
		{"two pings", func(s *Session) { s.Pings = 2 }, []string{"test_incomplete"}},
		{"no matching proof", func(s *Session) { s.ProofOK = false }, []string{"test_incomplete"}},
		{"no upload", func(s *Session) { s.Uploaded = false }, []string{"test_incomplete"}},
		{"nothing done", func(s *Session) { *s = Session{DeviceID: s.DeviceID, ExpiresAt: s.ExpiresAt} }, []string{"test_incomplete"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := validSession()
			tt.change(s)
			checkReasons(t, validRequest(), s, tt.want)
		})
	}
}

func TestABadTokenIsRejected(t *testing.T) {
	expired := validSession()
	expired.ExpiresAt = now
	used := validSession()
	used.Used = true
	otherDevice := validSession()
	otherDevice.DeviceID = uuid.MustParse("6f1c8a3e-2b4d-4e5f-8a9b-0c1d2e3f4a5b")
	tests := []struct {
		name    string
		session *Session
		want    []string
	}{
		{"unknown", nil, []string{"unknown_token"}},
		{"expired", expired, []string{"token_expired"}},
		{"used", used, []string{"token_used"}},
		{"another device's", otherDevice, []string{"token_device_mismatch"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkReasons(t, validRequest(), tt.session, tt.want)
		})
	}
}

func TestARemoteAddressOutsideTheWifiRangesIsRejectedOnlyWhenRangesAreSet(t *testing.T) {
	campus := []netip.Prefix{netip.MustParsePrefix("155.33.0.0/16"), netip.MustParsePrefix("2001:db8::/32")}
	tests := []struct {
		remote string
		wifi   []netip.Prefix
		want   []string
	}{
		{"8.8.8.8", nil, nil},
		{"155.33.17.4", campus, nil},
		{"::ffff:155.33.17.4", campus, nil},
		{"2001:db8::7", campus, nil},
		{"8.8.8.8", campus, []string{"not_campus_network"}},
		{"2001:4860::8888", campus, []string{"not_campus_network"}},
	}
	for _, tt := range tests {
		_, got := Check(validRequest(), validSession(), netip.MustParseAddr(tt.remote), tt.wifi, now)
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s with %d ranges: reasons = %v, want %v", tt.remote, len(tt.wifi), got, tt.want)
		}
	}
}

func TestEveryReasonIsReportedNotJustTheFirst(t *testing.T) {
	req := Request{
		Token:      "c0ffee",
		DeviceID:   "not-a-uuid",
		MeasuredAt: now.Add(-time.Hour),
		Lat:        91,
		Lon:        -200,
		AccuracyM:  0,
		Floor:      new(40),
		Signal:     new(200),
		Platform:   "windows",
		Network:    "cellular",
	}
	s := &Session{DeviceID: uuid.MustParse(device), ExpiresAt: now.Add(-time.Minute), Used: true}
	wifi := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	want := []string{
		"bad_device_id", "stale", "bad_location", "poor_accuracy", "bad_floor_value", "bad_signal",
		"bad_platform", "not_wifi", "token_expired", "token_used", "token_device_mismatch",
		"test_incomplete", "not_campus_network",
	}
	_, got := Check(req, s, phone, wifi, now)
	if !slices.Equal(got, want) {
		t.Errorf("reasons = %v\nwant      %v", got, want)
	}
}
