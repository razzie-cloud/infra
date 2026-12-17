package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func (f *fixture) checkStages(want ...[]string) {
	f.t.Helper()
	before := len(arr(f.state["deploys"]))
	f.execute(true)
	stages := arr(f.state["deploys"])[before:]
	equal(f.t, len(stages), len(want))
	for i, v := range stages {
		equal(f.t, keys(obj(obj(v)["services"])), want[i])
	}
}

func TestIncrementalCore(t *testing.T) {
	f := newFixture(t)
	f.execute(true)
	configs := clone(obj(f.state["config"]))
	f.state["commands"] = nil
	f.checkStages()
	equal(t, f.state["config"], configs)
	probes, inspections := 0, 0
	for _, v := range arr(f.state["commands"]) {
		a := arr(v)
		if a[0] == "service" && a[1] == "create" {
			probes++
			cmd := string(encode(a))
			if !strings.Contains(cmd, "--token-file") || !strings.Contains(cmd, "--ready-addresses") || strings.Contains(cmd, "--readiness-only") {
				t.Fatal("unchanged deploy omitted final acceptance")
			}
		}
		if a[0] == "inspect" && a[1] == "--type=task" {
			inspections++
			if len(a) < len(f.coreServices())+2 {
				t.Fatal("incomplete task inspection")
			}
		}
	}
	equal(t, probes, 1)
	equal(t, inspections, 1)

	services := func() object { return obj(obj(f.state["base"])["services"]) }
	obj(services()["files"])["image"] = "test/files:v2"
	f.checkStages([]string{"files"})
	at(f.state, "revisions")["test/files:v2"] = "republished"
	f.checkStages([]string{"files"})
	f.checkStages()
	for _, name := range []string{"chess", "chess-bot"} {
		obj(services()[name])["image"] = "test/" + name + ":v2"
	}
	f.checkStages([]string{"chess", "chess-bot"})
	at(at(obj(services()["notes"]), "deploy"), "labels")["caddy"] = "notes.example.test"
	f.checkStages([]string{"notes"})

	// Out-of-band changes and missing services cannot be hidden by a matching input.
	live := obj(f.state["service"])
	at(at(obj(live["custom-stack_files"]), "Spec"), "Mode")["Replicated"] = object{"Replicas": 3}
	delete(live, "custom-stack_gomoku")
	f.checkStages([]string{"files", "gomoku"})
	f.checkStages()
}

func TestIncrementalMountsAndPolicy(t *testing.T) {
	f := newFixture(t)
	f.execute(true)
	client := obj(obj(f.policy["clients"])["files"])
	client["allow"] = []any{object{"adapter": "postgres", "instance": "files"}}
	f.checkStages([]string{"database-broker"})
	client["generation"] = 2
	client["accepted_generations"] = []any{1, 2}
	f.checkStages([]string{"database-broker"}, []string{"files"})
	client["enabled"] = false
	f.checkStages([]string{"database-broker"}, []string{"files"})
	f.checkStages()
}

func TestIncrementalNoneAndConfigFile(t *testing.T) {
	f := newFixture(t)
	f.env["BROKER_AUTH_MODE"] = "none"
	path := filepath.Join(f.dir, "apps.json")
	must(os.WriteFile(path, []byte("{}"), 0600))
	doc := obj(f.state["base"])
	at(doc, "configs")["apps"] = object{"file": path}
	at(doc, "services")["landing"] = object{"image": "test/landing@sha256:" + strings.Repeat("a", 64), "configs": []any{object{"source": "apps"}}}
	f.execute(true)
	equal(t, obj(obj(f.state["pulls"])["landing"])["pull_policy"], "missing")
	f.checkStages()
	must(os.WriteFile(path, []byte(`{"apps":[]}`), 0600))
	f.checkStages([]string{"landing"})
	f.checkStages()
}

func TestIncrementalFailedAcceptance(t *testing.T) {
	f := newFixture(t)
	f.execute(true)
	before := clone(obj(f.state["config"]))
	at(obj(obj(obj(f.state["base"])["services"])["notes"]), "environment")["SETTING"] = "changed"
	f.state["fail_probe"] = true
	f.execute(false)
	equal(t, f.state["config"], before)
	delete(f.state, "fail_probe")
	f.checkStages([]string{"notes"})
	f.state["fail_probe"] = true
	count := len(arr(f.state["deploys"]))
	f.execute(false)
	equal(t, len(arr(f.state["deploys"])), count)
}

func TestIncrementalBaselineOwnership(t *testing.T) {
	f := newFixture(t)
	f.execute(true)
	for _, v := range obj(f.state["config"]) {
		if labels(obj(v))[label+"kind"] == "core-baseline" {
			labels(obj(v))[label+"deployment"] = "other"
		}
	}
	before := clone(obj(f.state["config"]))
	count := len(arr(f.state["deploys"]))
	f.execute(false)
	equal(t, f.state["config"], before)
	equal(t, len(arr(f.state["deploys"])), count)
}

func TestIncrementalRestoreBackendAndFull(t *testing.T) {
	f := newFixture(t)
	f.execute(true)
	delete(obj(f.state["service"]), "custom-stack_postgres")
	f.checkStages([]string{"postgres"})
	f.checkStages()
	all := f.coreServices()
	delete(all, "database-broker")
	f.env["DEPLOY_FULL"] = "1"
	f.checkStages([]string{"database-broker"}, keys(all))
}

// Exercise the actual Compose normalization and Swarm loader, without a daemon.
func TestIncrementalStackRendering(t *testing.T) {
	cli, err := exec.LookPath("docker")
	if err != nil {
		t.Skip("Docker CLI unavailable")
	}
	dir := t.TempDir()
	for _, name := range []string{"docker-stack.yml", "watchtower-scheduling.yml", ".env.example"} {
		b, err := os.ReadFile(filepath.Join("../..", name))
		if err != nil {
			t.Fatal(err)
		}
		if name == ".env.example" {
			for _, line := range strings.Split(string(b), "\n") {
				k, v, ok := strings.Cut(line, "=")
				if ok && !strings.HasPrefix(k, "#") {
					if v == "" && (strings.HasSuffix(k, "_IMAGE_TAG") || k == "CADDY_IMAGE") {
						v = "validation"
					}
					t.Setenv(k, v)
				}
			}
			continue
		}
		must(os.WriteFile(filepath.Join(dir, name), b, 0600))
	}
	t.Chdir(dir)
	t.Setenv("DOCKER_CONTEXT", "default")
	t.Setenv("DOCKER_CLI", cli)
	t.Setenv("WATCHTOWER_ELIGIBILITY_ENABLED", "true")
	d := newDeployment(context.Background())
	doc := d.render(d.base(), "")
	for _, kind := range []string{"configs", "secrets"} {
		for _, v := range obj(doc[kind]) {
			if path := str(obj(v)["file"]); path != "" {
				if !strings.HasPrefix(path, dir+string(os.PathSeparator)) {
					t.Fatal("fixture path outside temporary directory")
				}
				must(os.MkdirAll(filepath.Dir(path), 0700))
				must(os.WriteFile(path, []byte("fixture"), 0600))
			}
		}
	}
	before := serviceInputs(doc)
	services := obj(doc["services"])
	d.validateStack(extend(doc, object{"services": object{"files": services["files"]}}))
	at(doc, "secrets")["watchtower_eligibility_token"] = object{"external": true, "name": "replacement"}
	after := serviceInputs(doc)
	var changed []string
	for _, name := range keys(before) {
		if before[name] != after[name] {
			changed = append(changed, name)
		}
	}
	equal(t, changed, []string{"access-gateway", "watchtower"})
}

func TestIncrementalMultipleRepositoryDigests(t *testing.T) {
	f := newFixture(t)
	const image = "test/postgres:selected"
	f.state["multiple_digests"] = image
	f.state["other_revision"] = "old"
	f.execute(true)
	f.checkStages()
	// The old digest remains listed after the tag moves to another index.
	f.state["other_revision"] = ""
	at(f.state, "revisions")[image] = "new"
	f.checkStages([]string{"postgres"})
	f.checkStages()
	f.state["no_pull_digest"] = true
	f.checkStages([]string{"postgres"})
}
