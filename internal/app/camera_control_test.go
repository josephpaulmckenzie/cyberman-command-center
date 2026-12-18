package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeOnRequiresExplicitValidBoolean(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		want    bool
		wantErr bool
	}{
		{name: "on true", body: `{"on":true}`, want: true},
		{name: "on false", body: `{"on":false}`, want: false},
		{name: "armed false", body: `{"armed":false}`, want: false},
		{name: "missing", body: `{}`, wantErr: true},
		{name: "empty", body: "", wantErr: true},
		{name: "malformed", body: `{"on":`, wantErr: true},
		{name: "wrong type", body: `{"on":"true"}`, wantErr: true},
		{name: "trailing JSON", body: `{"on":false} {}`, wantErr: true},
		{name: "oversized", body: `{"on":true,"padding":"` + strings.Repeat("x", maxCameraControlBody) + `"}`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeOn(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body)))
			if (err != nil) != tt.wantErr {
				t.Fatalf("decodeOn error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Fatalf("decodeOn = %v, want %v", got, tt.want)
			}
		})
	}
}
