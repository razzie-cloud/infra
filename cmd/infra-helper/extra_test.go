package main

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func extraFixture(t *testing.T) *fixture {
	f := newFixture(t)
	obj(obj(f.policy["clients"])["razchess"])["allow"] = []any{object{"adapter": "valkey", "instance": "razchess"}, object{"adapter": "postgres", "instance": "chess_archive"}}
	f.env["BROKER_FETCH_IMAGE"] = "test/curl:selected"
	must(os.Mkdir(filepath.Join(f.dir, "extra"), 0700))
	for _, name := range []string{"chess.yml", "uuid.yaml"} {
		must(os.WriteFile(filepath.Join(f.dir, "extra", name), []byte("fixture"), 0600))
	}
	f.state["extra_base"] = object{
		"services": object{
			"razchess": object{"image": "test/razchess:selected", "labels": object{
				label + "env.REDIS_URI": "valkey/razchess?client=razchess",
			}, "command": []any{"--session-timeout", "5m"}},
			"uuid-server": object{"image": "test/uuid:selected"},
		},
		"networks": object{"extra-web": object{"external": true, "name": "custom-stack_extra-web"}},
	}
	f.state["fetch_response"] = "# broker URI\nredis://user:p$word@valkey:6379/2\n\n200"
	return f
}

func TestExtraDeployment(t *testing.T) {
	for _, mode := range []string{"token", "none"} {
		t.Run(mode, func(t *testing.T) {
			f := extraFixture(t)
			f.env["BROKER_AUTH_MODE"] = mode
			f.execute(true)
			before := clone(obj(f.state["service"]))
			secretLengths := f.lengths()
			f.execute(true, "--extra")
			final := f.final()
			equal(t, keys(obj(final["services"])), []string{"razchess", "uuid-server"})
			equal(t, obj(obj(obj(final["services"])["razchess"])["environment"])["REDIS_URI"], "redis://user:p$word@valkey:6379/2")
			equal(t, obj(obj(final["services"])["razchess"])["command"], []any{"--session-timeout", "5m"})
			equal(t, obj(final["networks"])["extra-web"], object{"external": true, "name": "custom-stack_extra-web"})
			equal(t, f.state["extra_files"], []any{"extra/chess.yml", "extra/uuid.yaml"})
			equal(t, f.lengths(), secretLengths)
			for name, service := range before {
				equal(t, obj(f.state["service"])[name], service)
			}
			for _, v := range arr(f.state["commands"]) {
				a := arr(v)
				if len(a) < 3 || a[0] != "exec" || a[2] != "curl" {
					continue
				}
				command := string(encode(a))
				if mode == "token" && (!strings.Contains(command, "--cacert") || !strings.Contains(command, "--expand-url") || !strings.Contains(command, "https://database-broker:8443")) {
					t.Fatal("missing verified, authenticated fetch")
				}
				if mode == "none" && (strings.Contains(command, "--expand-url") || !strings.Contains(command, "http://database-broker:8080")) {
					t.Fatal("invalid none-mode fetch")
				}
			}
		})
	}
}

func TestExtraPostgres(t *testing.T) {
	f := extraFixture(t)
	s := obj(obj(obj(f.state["extra_base"])["services"])["razchess"])
	s["labels"] = object{label + "env.DATABASE_URL": "postgres/chess_archive?client=razchess"}
	f.state["fetch_response"] = "postgres://user:password@postgres:5432/chess_archive\n200"
	f.execute(true)
	f.execute(true, "--extra")
	equal(t, obj(obj(obj(f.final()["services"])["razchess"])["environment"])["DATABASE_URL"], "postgres://user:password@postgres:5432/chess_archive")
}

// Use real curl against the broker's query-auth contract, with a disposable TLS server.
func TestExtraCurlAuthentication(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl 8.3+ unavailable")
	}
	for _, authorized := range []bool{true, false} {
		t.Run(str(authorized), func(t *testing.T) {
			f := extraFixture(t)
			const token = "test-token+&?#"
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if !authorized || r.URL.Path != "/v1/instances/valkey/razchess/uri" || len(q["client"]) != 1 || q.Get("client") != "razchess" || len(q["token"]) != 1 || q.Get("token") != token || r.Header.Get("Authorization") != "" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				w.Header().Set("Content-Type", "text/uri-list")
				_, _ = w.Write([]byte("redis://user:p$word@valkey:6379/2"))
			}))
			defer server.Close()
			ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
			must(os.WriteFile(f.env["BROKER_CA_FILE"], ca, 0600))
			f.env["BROKER_ORIGIN"] = server.URL
			f.env["TEST_CURL_CA_FILE"] = f.env["BROKER_CA_FILE"]
			f.env["TEST_CURL_TOKEN_FILE"] = filepath.Join(f.dir, "curl-token")
			must(os.WriteFile(f.env["TEST_CURL_TOKEN_FILE"], []byte(" \n"+token+"\n"), 0600))
			f.execute(true)
			f.state["real_curl"] = true
			before := len(arr(f.state["deploys"]))
			output := f.execute(authorized, "--extra")
			if strings.Contains(output, token) || strings.Contains(string(encode(f.state)), token) {
				t.Fatal("fetch retained the token in output or Docker arguments")
			}
			if authorized {
				equal(t, obj(obj(obj(f.final()["services"])["razchess"])["environment"])["REDIS_URI"], "redis://user:p$word@valkey:6379/2")
			} else {
				equal(t, len(arr(f.state["deploys"])), before)
			}
		})
	}
}

func TestExtraFailureLeavesAppsUntouched(t *testing.T) {
	for _, failure := range []string{"fetch", "malformed", "redirect", "multiple", "wrong-scheme", "policy", "disabled", "missing-token", "missing-master", "missing-core", "mode"} {
		t.Run(failure, func(t *testing.T) {
			f := extraFixture(t)
			f.execute(true)
			switch failure {
			case "fetch":
				f.state["fail_fetch"] = true
			case "malformed":
				f.state["fetch_response"] = "invalid response\n200"
			case "redirect":
				f.state["fetch_response"] = "redis://user:pass@valkey/2\n302"
			case "multiple":
				f.state["fetch_response"] = "redis://user:pass@valkey/2\nredis://user:pass@valkey/3\n200"
			case "wrong-scheme":
				f.state["fetch_response"] = "postgres://user:pass@postgres/db\n200"
			case "policy":
				obj(obj(f.policy["clients"])["razchess"])["allow"] = []any{}
			case "disabled":
				obj(obj(f.policy["clients"])["razchess"])["enabled"] = false
				f.execute(true)
			case "missing-token", "missing-master":
				for name, value := range obj(f.state["secret"]) {
					l := labels(obj(value))
					if (failure == "missing-master" && l[label+"kind"] == "master") || (failure == "missing-token" && l[label+"client"] == "razchess") {
						delete(obj(f.state["secret"]), name)
					}
				}
			case "missing-core":
				delete(obj(f.state["service"]), "custom-stack_database-broker")
			case "mode":
				f.env["BROKER_AUTH_MODE"] = "none"
			}
			before := len(arr(f.state["deploys"]))
			output := f.execute(false, "--extra")
			if strings.Contains(output, "sensitive-partial-uri") {
				t.Fatal("failed fetch leaked URI")
			}
			equal(t, len(arr(f.state["deploys"])), before)
		})
	}
}

func TestExtraOfflineCheck(t *testing.T) {
	f := extraFixture(t)
	f.execute(true, "--extra", "--check")
	for _, v := range arr(f.state["commands"]) {
		a := arr(v)
		if a[0] != "compose" && !(a[0] == "stack" && a[1] == "config") {
			t.Fatal("offline check contacted daemon")
		}
	}
}

func TestExtraInvalidBindings(t *testing.T) {
	for _, binding := range []string{"mysql/db?client=test", "postgres/../files?client=test", "valkey/db?client=test&other=true", "valkey/db?client=bad-client"} {
		t.Run(binding, func(t *testing.T) {
			f := extraFixture(t)
			obj(obj(obj(obj(f.state["extra_base"])["services"])["razchess"])["labels"])[label+"env.REDIS_URI"] = binding
			f.execute(false, "--extra", "--check")
		})
	}
}

func TestExtraRedisAlias(t *testing.T) {
	f := extraFixture(t)
	obj(obj(f.policy["clients"])["razchess"])["allow"] = []any{object{"adapter": "dragonfly", "instance": "razchess"}}
	obj(obj(obj(obj(f.state["extra_base"])["services"])["razchess"])["labels"])[label+"env.REDIS_URI"] = "redis/razchess?client=razchess"
	f.execute(true)
	f.execute(true, "--extra")
}

// Exercise real Compose/Swarm rendering offline, including shell and URI dollars.
func TestExtraYAMLRoundTrip(t *testing.T) {
	cli, err := exec.LookPath("docker")
	if err != nil {
		t.Skip("Docker CLI unavailable")
	}
	files, err := filepath.Glob("../../extra/*.yml")
	if err != nil || len(files) != 4 {
		t.Fatal("missing extra YAML definitions")
	}
	dir := t.TempDir()
	var copied []string
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(dir, filepath.Base(path))
		if err := os.WriteFile(target, data, 0600); err != nil {
			t.Fatal(err)
		}
		copied = append(copied, target)
	}
	t.Chdir(dir)
	t.Setenv("DOCKER_CONTEXT", "default")
	t.Setenv("DOCKER_CLI", cli)
	t.Setenv("STACK_NAME", "roundtrip")
	t.Setenv("DOMAIN", "example.test")
	d := newDeployment(context.Background())
	doc := d.compose(copied...)
	egress := obj(obj(doc["networks"])["uuid-egress"])
	equal(t, egress["driver"], "overlay")
	if egress["internal"] == true || egress["external"] == true {
		t.Fatal("deploy-extra must create an outbound-enabled UUID network")
	}
	for _, name := range []string{"0x40hues", "uuid-server", "geoip-server", "razchess"} {
		want := object{"extra-web": nil}
		switch name {
		case "uuid-server":
			want["uuid-egress"] = nil
		case "geoip-server", "razchess":
			want["internal"] = nil
		}
		equal(t, obj(obj(doc["services"])[name])["networks"], want)
	}
	bindings := extraBindings(doc)
	equal(t, len(bindings), 2)
	for _, b := range bindings {
		at(obj(obj(doc["services"])[b.service]), "environment")[b.variable] = "redis://user:p$$word@valkey:6379/2"
	}
	d.validateStack(doc)
	stackFile(doc, func(path string) {
		rendered := string(d.docker.call("stack", "config", "-c", path))
		for _, expected := range []string{"roundtrip_internal", "roundtrip_extra-web", "uuid.example.test", "geoip.example.test", "razchess.example.test", "p$word", `--redis "$REDIS_URI"`} {
			if !strings.Contains(rendered, expected) {
				t.Fatalf("rendered stack missing %q", expected)
			}
		}
		if strings.Contains(rendered, label+"env.") {
			t.Fatal("broker declaration leaked into deployed labels")
		}
	})
}
