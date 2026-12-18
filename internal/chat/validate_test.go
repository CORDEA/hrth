package chat

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateName(t *testing.T) {
	tests := []struct {
		name string
		want error
	}{
		{"codex", nil},
		{"claude code", nil},
		{"レビュアー", nil},
		{"a", nil},
		{strings.Repeat("あ", 32), nil},
		{strings.Repeat("a", 33), ErrNameTooLong},
		{"", ErrNameRequired},
		{"   ", ErrNameRequired},
		{"\t\n", ErrNameRequired},
		{" codex", ErrNameSpacing},
		{"codex ", ErrNameSpacing},
		{"co\ndex", ErrNameInvalid},
		{"co\x1b[31mdex", ErrNameInvalid},
		{"co\u0085dex", ErrNameInvalid},
		{"co‮dex", ErrNameInvalid},
		{"co⁦dex", ErrNameInvalid},
		{"co dex", ErrNameInvalid},
		{"co\xffdex", ErrNameEncoding},
	}
	for _, tt := range tests {
		if got := ValidateName(tt.name); !errors.Is(got, tt.want) {
			t.Errorf("ValidateName(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestValidateContent(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    error
	}{
		{"simple", "Implementation completed.", nil},
		{"multiline", "line 1\n  indented\n\ttabbed\n", nil},
		{"escape sequences are stored", "\x1b[31mred\x1b[0m", nil},
		{"at limit", strings.Repeat("a", MaxContentBytes), nil},
		{"over limit", strings.Repeat("a", MaxContentBytes+1), ErrContentTooLarge},
		{"multibyte over limit", strings.Repeat("あ", MaxContentBytes/3+1), ErrContentTooLarge},
		{"empty", "", ErrContentEmpty},
		{"whitespace only", " \n\t\r\n", ErrContentEmpty},
		{"invalid utf8", "ok\xc3\x28", ErrContentEncoding},
	}
	for _, tt := range tests {
		if got := ValidateContent(tt.content); !errors.Is(got, tt.want) {
			t.Errorf("%s: ValidateContent = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestValidateRoomID(t *testing.T) {
	valid := []string{"8f2a9c31d4e7", "000000000000", "ffffffffffff"}
	invalid := []string{"", "8f2a9c31d4e", "8f2a9c31d4e7a", "8F2A9C31D4E7", "8f2a9c31d4eg", "8f2a9c31d4e ", "../../etc/pa"}
	for _, id := range valid {
		if err := ValidateRoomID(id); err != nil {
			t.Errorf("ValidateRoomID(%q) = %v, want nil", id, err)
		}
	}
	for _, id := range invalid {
		if err := ValidateRoomID(id); !errors.Is(err, ErrRoomIDInvalid) {
			t.Errorf("ValidateRoomID(%q) = %v, want ErrRoomIDInvalid", id, err)
		}
	}
}

func TestValidateRanges(t *testing.T) {
	for _, n := range []int{1, 50, 1000} {
		if err := ValidateLimit(n); err != nil {
			t.Errorf("ValidateLimit(%d) = %v", n, err)
		}
	}
	for _, n := range []int{-1, 0, 1001} {
		if ValidateLimit(n) == nil {
			t.Errorf("ValidateLimit(%d) = nil, want error", n)
		}
	}
	for _, n := range []int{1, 30, 300} {
		if err := ValidateTimeout(n); err != nil {
			t.Errorf("ValidateTimeout(%d) = %v", n, err)
		}
	}
	for _, n := range []int{0, 301} {
		if ValidateTimeout(n) == nil {
			t.Errorf("ValidateTimeout(%d) = nil, want error", n)
		}
	}
}

func TestNewRoomID(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		id, err := NewRoomID()
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateRoomID(id); err != nil {
			t.Fatalf("NewRoomID() = %q: %v", id, err)
		}
		if seen[id] {
			t.Fatalf("duplicate room ID %q", id)
		}
		seen[id] = true
	}
}
