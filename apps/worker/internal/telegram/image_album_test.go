package telegram

import "testing"

func TestAlbumPageOverflow(t *testing.T) {
	cases := []struct {
		name      string
		pages     int
		pageBytes int64
		size      int64
		want      bool
	}{
		{"first page", 0, 0, 1024, false},
		{"ninth page", 8, 1024, 1024, false},
		{"tenth page", 9, 1024, 1024, false},
		{"eleventh page", 10, 1024, 1024, true},
		{"far beyond limit", 25, 1024, 1024, true},
		{"bytes stay within budget", 3, MaxAlbumBytes - 1024, 1024, false},
		{"bytes exceed budget", 3, MaxAlbumBytes, 1, true},
		{"page limit before byte limit", 10, 0, 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := albumPageOverflow(tc.pages, tc.pageBytes, tc.size); got != tc.want {
				t.Fatalf("albumPageOverflow(%d, %d, %d) = %v, want %v", tc.pages, tc.pageBytes, tc.size, got, tc.want)
			}
		})
	}
}
