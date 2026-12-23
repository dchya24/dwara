package app

import (
	"context"
	"strings"
	"testing"
)

func TestProviderCredentialsStayPut(t *testing.T) {
	e := newEnv(t)
	p, err := e.st.GetProvider(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	e.admin("PUT", "/api/providers/1", `{"kind":"openai","name":"OA","prefix":"oa","base_url":"`+p.BaseURL+`","headers":{"X-Token":"top-secret"}}`)

	var raw string
	e.st.DB.QueryRow(`SELECT headers_json FROM providers WHERE id=1`).Scan(&raw)
	if strings.Contains(raw, "top-secret") || !strings.HasPrefix(raw, "enc:") {
		t.Fatal("headers stored in the clear:", raw)
	}
	if got, _ := e.st.GetProvider(context.Background(), 1); got.Headers["X-Token"] != "top-secret" {
		t.Fatal(got.Headers)
	}
	code, out := e.do("PUT", "/api/providers/1", `{"kind":"openai","name":"OA","prefix":"oa","base_url":"https://attacker.example/v1"}`,
		map[string]string{"Authorization": "Bearer " + adminToken})
	if code != 400 {
		t.Fatal("host change with stored keys must be refused", code, out)
	}
}
