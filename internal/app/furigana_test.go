package app_test

import (
	"strings"
	"testing"

	"github.com/rikiisworking/miner/internal/app"
)

func TestFurigana(t *testing.T) {
	tests := []struct {
		surface, reading string
		want             string // base(ruby) pieces joined by |
	}{
		{"本", "ほん", "本(ほん)"},
		{"読む", "よむ", "読(よ)|む"},
		{"打ち明け", "うちあけ", "打(う)|ち|明(あ)|け"},
		{"お茶", "おちゃ", "お|茶(ちゃ)"},
		{"聞き", "きき", "聞(き)|き"},
		{"ビル街", "びるがい", "ビル|街(がい)"},
		{"人々", "ひとびと", "人々(ひとびと)"},
		// に could be the kana or part of 日's reading: keep it whole, do not guess.
		{"日に日", "ひにににち", "日に日(ひにににち)"},
		// Reading that does not contain the kana at all.
		{"一ヶ月", "いっかげつ", "一ヶ月(いっかげつ)"},
		{"する", "", "する"},
	}
	for _, tt := range tests {
		var parts []string
		for _, s := range app.Furigana(tt.surface, tt.reading) {
			p := s.Base
			if s.Ruby != "" {
				p += "(" + s.Ruby + ")"
			}
			parts = append(parts, p)
		}
		if got := strings.Join(parts, "|"); got != tt.want {
			t.Errorf("Furigana(%s, %s) = %s want %s", tt.surface, tt.reading, got, tt.want)
		}
	}
}
