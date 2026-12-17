package main

import (
	"encoding/base64"
	"fmt"
	"maps"
	"os"
	"reflect"
	"regexp"
	"strings"
	"time"
)

// Let Compose pull through the selected daemon. A tag (even a versioned
// one) can move. Only an explicit digest can safely use the daemon cache.
func (d *deployment) pullImages(services object) map[string]string {
	pull := object{}
	images := object{}
	for name, v := range services {
		image := str(obj(v)["image"])
		policy := "always"
		if strings.Contains(image, "@sha256:") {
			policy = "missing"
		}
		pull[name] = object{"image": image, "pull_policy": policy}
		images[image] = true
	}
	d.docker.run(encode(object{"services": pull}), false, 300*time.Second,
		"compose", "--parallel", "4", "-p", "razcloud-preflight", "-f", "-", "pull", "--quiet")

	// A cached image can have multiple repository digests for the same
	// repository. Only the pull response identifies which one the tag selects.
	names := keys(images)
	inspected := arr(decode(d.docker.call(append([]string{"image", "inspect"}, names...)...)))
	if len(inspected) != len(names) {
		fail("Incomplete image inspection")
	}
	resolved := map[string]string{}
	for i, name := range names {
		if _, pin, ok := strings.Cut(name, "@"); ok {
			resolved[name] = pin
			continue
		}
		digests := object{}
		for _, ref := range arr(obj(inspected[i])["RepoDigests"]) {
			if _, pin, ok := strings.Cut(str(ref), "@"); ok {
				digests[pin] = true
			}
		}
		if len(digests) == 1 {
			resolved[name] = keys(digests)[0]
		} else {
			out := d.docker.run(nil, false, 300*time.Second, "image", "pull", name)
			matches := pullDigest.FindAllSubmatch(out, -1)
			// Unknown output formats still fall back to stack deploy.
			if len(matches) == 1 {
				resolved[name] = string(matches[0][1])
			}
		}
	}
	return resolved
}

var pullDigest = regexp.MustCompile(`(?m)^Digest: (sha256:[0-9a-f]{64})\r?$`)

// Hash the rendered service and its referenced stack inputs. In particular
// broker mounts use stable logical names even when external names change.
func serviceInputs(doc object) object {
	inputs := object{}
	for name, v := range obj(doc["services"]) {
		service := obj(v)
		fields := object{"service": service}
		for _, kind := range []string{"configs", "secrets", "volumes", "networks"} {
			refs := object{}
			include := func(key string) {
				def := obj(obj(doc[kind])[key])
				refs[key] = def
				if path := str(def["file"]); path != "" {
					data, err := os.ReadFile(path)
					must(err)
					// Compose expands local paths. Only file content matters to Swarm.
					refs[key] = extend(def, object{"file": digest(data)})
				}
			}
			if kind == "networks" {
				for key := range obj(service[kind]) {
					include(key)
				}
			} else {
				for _, mount := range arr(service[kind]) {
					include(str(obj(mount)["source"]))
				}
			}
			fields[kind] = refs
		}
		inputs[name] = digest(encode(fields))
	}
	return inputs
}

// Pair the input with Swarm's own accepted Spec. Comparing each side with
// its previous value avoids implementing Docker's Compose-to-Spec conversion.
func fingerprint(input any, live object) string {
	return digest(encode([]any{input, live["ID"], live["Spec"]}))
}

func deployedDigest(s object) string {
	template := obj(obj(s["Spec"])["TaskTemplate"])
	_, pin, _ := strings.Cut(str(obj(template["ContainerSpec"])["Image"]), "@")
	return pin
}

func (d *deployment) deployCore(final, migration object, images map[string]string) {
	d.validateStack(final)
	services := obj(final["services"])
	inputs := serviceInputs(final)
	name := resourceName(d.prefix + "-core-v1")
	owner := extend(d.owner, object{"kind": "core-baseline"})
	baseline := d.docker.inspect("config", name)
	before := object{}
	if baseline != nil {
		own(baseline, owner)
		data, err := base64.StdEncoding.DecodeString(str(obj(baseline["Spec"])["Data"]))
		must(err)
		before = obj(decode(data))
	}
	live := d.services(services)
	changed := object{}
	for key, v := range services {
		s := obj(live[key])
		image := str(obj(v)["image"])
		pin := deployedDigest(s)
		if migration != nil || d.env["DEPLOY_FULL"] == "1" || str(s["ID"]) == "" ||
			pin == "" || pin != images[image] || before[key] != fingerprint(inputs[key], s) {
			changed[key] = v
		}
	}
	fmt.Printf("Core deployment: %d of %d services selected", len(changed), len(services))
	if len(changed) > 0 {
		fmt.Print(" (", strings.Join(keys(changed), ", "), ")")
	}
	fmt.Println()

	// Keep the full staged cutover for a tokenless installation. Otherwise
	// only a broker change or missing backend needs the broker readiness gate.
	remaining := maps.Clone(changed)
	if d.mode == "token" {
		first := object{}
		for _, key := range []string{"postgres", "valkey", "nats"} {
			if services[key] != nil && live[key] == nil {
				first[key] = services[key]
			}
		}
		if migration != nil {
			first["database-broker"] = obj(migration["services"])["database-broker"]
			d.validateStack(migration)
			d.stageReady(migration, first, "legacy broker TLS preparation")
			d.stageReady(migration, obj(migration["services"]), "authenticated consumer migration")
		} else if changed["database-broker"] != nil || len(first) > 0 {
			if changed["database-broker"] != nil {
				first["database-broker"] = services["database-broker"]
			}
			d.stageReady(final, first, "broker policy and key rollout")
			for key := range first {
				delete(remaining, key)
			}
		}
	}
	if len(remaining) > 0 {
		d.announce("core service rollout")
		d.submit(final, remaining)
	}
	d.announce("verify core services")
	snapshot := d.converge(services)
	if d.mode == "token" {
		d.announce("enforcement active; verify scoped access")
		d.acceptance(final, false, snapshot)
	}

	// Only replace our own disposable baseline, by ID, under the deployment
	// lock. An interruption between rm and create forces a full reconciliation.
	after := object{}
	for key, input := range inputs {
		s := obj(snapshot.services[key])
		after[key] = fingerprint(input, s)
		if changed[key] == nil && after[key] != before[key] {
			fail("Service changed during deployment: " + key)
		}
		if pin := images[str(obj(services[key])["image"])]; pin != "" && deployedDigest(s) != pin {
			fail("Swarm image differs from preflight: " + key)
		}
	}
	if reflect.DeepEqual(before, after) {
		return
	}
	if baseline != nil {
		d.docker.call("config", "rm", str(baseline["ID"]))
	}
	args := append([]string{"config", "create"}, labelArgs(owner)...)
	d.docker.input(encode(after), append(args, name, "-")...)
}

func (d *deployment) submit(doc, selected object) {
	stackFile(extend(doc, object{"services": selected}), func(p string) {
		d.docker.call("stack", "deploy", "--with-registry-auth", "-c", p, d.stack)
	})
}

func (d *deployment) stageReady(doc, selected object, stage string) {
	d.announce(stage)
	d.submit(doc, selected)
	// A missing backend can be restored without submitting the existing broker.
	check := maps.Clone(selected)
	check["database-broker"] = obj(doc["services"])["database-broker"]
	snapshot := d.converge(check)
	d.acceptance(extend(doc, object{"services": check}), true, snapshot)
}
