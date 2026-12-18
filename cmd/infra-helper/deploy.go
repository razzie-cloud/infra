package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"
)

func (d *deployment) prepareNATS(base object) {
	services := obj(base["services"])
	if services["nats"] == nil {
		return
	}
	secret := obj(obj(base["secrets"])["nats_broker"])
	path := str(secret["file"])
	if path == "" {
		fail("NATS broker identity file is missing from the stack configuration")
	}
	dir := filepath.Dir(path)
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		for _, name := range []string{"nats.conf", "broker.json"} {
			info, err := os.Stat(filepath.Join(dir, name))
			if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
				fail("NATS identity is incomplete; restore the original files in NATS_IDENTITY_DIR")
			}
		}
		return
	}
	if d.docker.inspect("service", d.stack+"_nats") != nil ||
		d.docker.inspect("volume", d.stack+"_nats_data") != nil ||
		d.docker.inspect("config", d.stack+"_nats_config") != nil ||
		d.docker.inspect("secret", d.stack+"_nats_broker") != nil {
		fail("Swarm NATS already exists; restore its original files in NATS_IDENTITY_DIR")
	}

	image := str(obj(services["database-broker"])["image"])
	raw := d.docker.run(nil, true, 90*time.Second, "run", "--rm", "--network", "none", "--read-only", "--log-driver", "none",
		"--entrypoint", "/database-broker", image, "nats-init", "-")
	var identity struct {
		Config string `json:"config"`
		Broker string `json:"broker"`
	}
	if err := json.Unmarshal(raw, &identity); err != nil || identity.Config == "" || !json.Valid([]byte(identity.Broker)) {
		fail("Selected broker image did not generate a valid NATS identity")
	}
	must(os.MkdirAll(filepath.Dir(dir), 0700))
	temp, err := os.MkdirTemp(filepath.Dir(dir), ".nats-*")
	must(err)
	defer os.RemoveAll(temp)
	must(os.WriteFile(filepath.Join(temp, "nats.conf"), []byte(identity.Config), 0644))
	must(os.WriteFile(filepath.Join(temp, "broker.json"), []byte(identity.Broker), 0600))
	must(os.Rename(temp, dir))
}

func taskSpec(spec object) object {
	s := clone(spec)
	if s["Placement"] != nil {
		p := obj(s["Placement"])
		// Registry platform metadata can change without replacing running tasks.
		// Keep placement constraints/preferences and all container settings exact.
		delete(p, "Platforms")
		if len(p) == 0 {
			delete(s, "Placement")
		}
	}
	if s["Runtime"] == nil {
		s["Runtime"] = "container"
	}
	// With no explicit policy Swarm fills in the service defaults but can
	// omit the entire policy on the task. Preserve every explicit override.
	if s["RestartPolicy"] == nil {
		s["RestartPolicy"] = object{"Condition": "any", "Delay": 5000000000, "MaxAttempts": 0}
	} else {
		r := obj(s["RestartPolicy"])
		if r["Delay"] == nil {
			r["Delay"] = 5000000000
		}
	}
	if s["ContainerSpec"] != nil {
		c := obj(s["ContainerSpec"])
		if c["StopGracePeriod"] == nil {
			c["StopGracePeriod"] = 10000000000
		}
		if c["DNSConfig"] == nil {
			c["DNSConfig"] = object{}
		}
	}
	return clone(s)
}
func (d *deployment) previousBroker() (object, bool) {
	o := d.docker.inspect("service", d.stack+"_database-broker")
	if o == nil {
		return nil, false
	}
	c := obj(obj(obj(o["Spec"])["TaskTemplate"])["ContainerSpec"])
	e := map[string]string{}
	for _, v := range arr(c["Env"]) {
		k, v, ok := strings.Cut(str(v), "=")
		if ok {
			e[k] = v
		}
	}
	args := arr(c["Args"])
	mode := e["AUTH_MODE"]
	hasConfig := e["AUTH_POLICY_FILE"] != "" || e["AUTH_KEY_FILES"] != ""
	for i, v := range args {
		a := str(v)
		if strings.HasPrefix(a, "--auth-mode=") {
			mode = strings.TrimPrefix(a, "--auth-mode=")
		} else if a == "--auth-mode" && i+1 < len(args) {
			mode = str(args[i+1])
		}
		if strings.HasPrefix(a, "--auth-policy-file") || strings.HasPrefix(a, "--auth-key-files") {
			hasConfig = true
		}
	}
	if mode != "" && mode != "token" && mode != "none" {
		fail("Unknown deployed authentication mode")
	}
	return o, str(labels(o)[label+"enforced"]) == "token" || mode == "token" || (mode != "none" && hasConfig)
}
func (d *deployment) preflight(base object) map[string]string {
	info := obj(decode(d.docker.call("info", "--format", "{{json .Swarm}}")))
	if info["ControlAvailable"] != true || str(info["LocalNodeState"]) != "active" || str(info["NodeID"]) == "" {
		fail("Selected Docker context must reach an active Swarm manager")
	}
	d.manager = str(info["NodeID"])
	_, enforced := d.previousBroker()
	if d.mode == "none" && enforced {
		fail("Refusing to downgrade an enforcing installation to none")
	}
	images := d.pullImages(obj(base["services"]))
	if d.mode == "token" {
		if !regexp.MustCompile(`^https://[A-Za-z0-9.-]+(?::[0-9]+)?$`).MatchString(d.origin()) {
			fail("Production token discovery requires an exact HTTPS broker origin")
		}
		port := intValue(brokerPort(d.origin()))
		if port < 1 || port > 65535 || port == 8080 || port == 8081 {
			fail("Broker HTTPS port must be valid and separate from legacy/health ports")
		}
		d.publicPolicy = readPublic(d.setting("BROKER_CLIENTS_FILE", "./broker-clients.yml"))
		image := str(obj(obj(base["services"])["database-broker"])["image"])
		a := []string{"run", "--rm", "-i", "--network", "none", "--read-only", "--log-driver", "none", "--entrypoint", "/broker-token", image}
		d.policy = obj(decode(d.docker.input(d.publicPolicy, append(a, "validate", "--policy", "-", "--deployment-id", d.identity)...)))
		d.ca = readPublic(d.setting("BROKER_CA_FILE", "./pki/broker-ca.pem"))
		d.cert = readPublic(d.setting("BROKER_TLS_CERT_FILE", "./pki/broker.pem"))
		d.docker.input(encode(object{"ca": string(d.ca), "cert": string(d.cert)}), append(a, "validate-tls", "--hostname", brokerURL(d.origin()).Hostname())...)
		name := d.setting("BROKER_TLS_KEY_SECRET", "")
		if name == "" || d.docker.inspect("secret", name) == nil {
			fail("Operator-managed broker TLS key secret is required")
		}
	}
	doc := d.render(base, "")
	d.validateStack(doc)
	return images
}
func (d *deployment) execute(check bool) {
	base := d.base()
	if check {
		d.validateStack(d.render(base, ""))
		return
	}
	d.announce("preflight")
	images := d.preflight(base)
	defer d.cleanup()
	d.acquire()
	previous, enforced := d.previousBroker()
	if d.mode == "none" && enforced {
		fail("Refusing to downgrade an enforcing installation to none")
	}
	d.announce("prepare reusable resources")
	d.prepareNATS(base)
	secrets := []string{"postgres_password", "valkey_password", "chess_bot_token"}
	if name := str(obj(obj(base["secrets"])["watchtower_eligibility_token"])["name"]); name != "" {
		secrets = append(secrets, name)
	}
	if name := str(obj(obj(base["secrets"])["watchtower_telegram_key"])["name"]); name != "" {
		secrets = append(secrets, name)
	}
	for _, name := range secrets {
		if d.docker.inspect("secret", name) == nil {
			d.docker.input([]byte(fmt.Sprintf("%x", random(32))), "secret", "create", name, "-")
		}
	}
	if d.mode == "none" {
		d.deployCore(d.render(base, ""), nil, images)
		return
	}
	for _, k := range arr(d.policy["accepted_key_ids"]) {
		d.master(str(k))
	}
	d.configs["policy"] = d.config("policy", d.publicPolicy)
	d.configs["policy_digest"] = digest(d.publicPolicy)
	d.configs["ca"] = d.config("ca", d.ca)
	d.configs["cert"] = d.config("cert", d.cert)
	d.prepareTokens(str(obj(obj(base["services"])["database-broker"])["image"]), d.manager)
	final := d.render(base, "")
	var interim object
	if previous != nil && !enforced {
		fmt.Println("Migrating existing tokenless deployment; exposure remains until enforcement cutover.")
		interim = d.render(base, "none")
		b := obj(obj(interim["services"])["database-broker"])
		at(b, "environment")["LEGACY_HTTP_PORT"] = "8080"
		delete(at(at(b, "deploy"), "labels"), label+"enforced")
	}
	d.deployCore(final, interim, images)
}

// Use the same task observations for convergence and per-replica probes.
type swarmSnapshot struct {
	services object
	tasks    map[string][]object
	health   map[string]string
}

func (d *deployment) services(wanted object) object {
	var names []string
	for _, name := range strings.Fields(string(d.docker.call("service", "ls", "--format", "{{.Name}}"))) {
		if key, ok := strings.CutPrefix(name, d.stack+"_"); ok && wanted[key] != nil {
			names = append(names, name)
		}
	}
	live := object{}
	if len(names) > 0 {
		for _, v := range arr(decode(d.docker.call(append([]string{"service", "inspect"}, names...)...))) {
			name := str(obj(obj(v)["Spec"])["Name"])
			live[strings.TrimPrefix(name, d.stack+"_")] = v
		}
	}
	return live
}

func (d *deployment) snapshot(wanted object) swarmSnapshot {
	s := swarmSnapshot{d.services(wanted), map[string][]object{}, map[string]string{}}
	if len(s.services) == 0 {
		return s
	}
	byID := map[string]string{}
	args := []string{"service", "ps", "--filter", "desired-state=running", "--no-trunc", "--format", "{{.ID}}"}
	for _, key := range keys(s.services) {
		id := str(obj(s.services[key])["ID"])
		byID[id] = key
		args = append(args, id)
	}
	ids := strings.Fields(string(d.docker.call(args...)))
	if len(ids) == 0 {
		return s
	}
	var containers []string
	for _, v := range arr(decode(d.docker.call(append([]string{"inspect", "--type=task"}, ids...)...))) {
		t := obj(v)
		key := byID[str(t["ServiceID"])]
		s.tasks[key] = append(s.tasks[key], t)
		status := obj(t["Status"])
		cid := str(obj(status["ContainerStatus"])["ContainerID"])
		if str(t["NodeID"]) == d.manager && status["State"] == "running" && cid != "" {
			containers = append(containers, cid)
		}
	}
	if len(containers) > 0 {
		for _, v := range arr(decode(d.docker.call(append([]string{"container", "inspect"}, containers...)...))) {
			c := obj(v)
			s.health[str(c["Id"])] = str(obj(obj(c["State"])["Health"])["Status"])
		}
	}
	return s
}

func (d *deployment) converge(services object) swarmSnapshot {
	end := time.Now().Add(d.timeout)
	lastWaiting := ""
	for time.Now().Before(end) {
		snapshot := d.snapshot(services)
		var pending []string
		for _, name := range keys(services) {
			desired := obj(services[name])
			actual := obj(snapshot.services[name])
			if len(actual) == 0 {
				pending = append(pending, name+" (service unavailable)")
				continue
			}
			update := str(obj(actual["UpdateStatus"])["State"])
			switch update {
			case "paused", "rollback_paused", "rollback_started", "rollback_completed":
				fail("Service update failed or rolled back: " + name)
			}
			spec := obj(actual["Spec"])
			template := obj(spec["TaskTemplate"])
			if strings.Split(str(obj(template["ContainerSpec"])["Image"]), "@")[0] != strings.Split(str(desired["image"]), "@")[0] {
				pending = append(pending, name+" (image mismatch)")
				continue
			}
			countValue := obj(obj(spec["Mode"])["Replicated"])["Replicas"]
			count := 0
			if countValue == nil {
				summary := strings.Split(string(d.docker.call("service", "ls", "--filter", "name="+d.stack+"_"+name, "--format", "{{.Name}} {{.Replicas}}")), "\n")
				found := false
				for _, line := range summary {
					fields := strings.Fields(line)
					if len(fields) > 1 && fields[0] == d.stack+"_"+name {
						_, n, ok := strings.Cut(fields[1], "/")
						if ok {
							count = intValue(n)
							found = true
						}
					}
				}
				if !found {
					pending = append(pending, name+" (replica count unavailable)")
					continue
				}
			} else {
				count = intValue(countValue)
			}
			running := 0
			target := taskSpec(template)
			for _, t := range snapshot.tasks[name] {
				status := obj(t["Status"])
				if str(status["State"]) != "running" || !reflect.DeepEqual(taskSpec(obj(t["Spec"])), target) {
					continue
				}
				cid := str(obj(status["ContainerStatus"])["ContainerID"])
				if str(t["NodeID"]) == d.manager && cid != "" {
					health, found := snapshot.health[cid]
					if !found || health != "" && health != "healthy" {
						continue
					}
				}
				running++
			}
			if running != count || len(snapshot.tasks[name]) != count || update == "updating" {
				pending = append(pending, fmt.Sprintf("%s (%d/%d ready)", name, running, count))
			}
		}
		if len(pending) == 0 {
			return snapshot
		}
		waiting := strings.Join(pending, ", ")
		if waiting != lastWaiting {
			fmt.Println("Waiting for services: " + waiting)
			lastWaiting = waiting
		}
		d.pause(2 * time.Second)
	}
	fail("Readiness/convergence deadline exceeded; waiting for: " + lastWaiting)
	return swarmSnapshot{}
}
func (d *deployment) addresses(tasks []object, port string) []string {
	var addresses []string
	for _, t := range tasks {
		before := len(addresses)
		for _, a := range arr(t["NetworksAttachments"]) {
			attachment := obj(a)
			if str(obj(obj(attachment["Network"])["Spec"])["Name"]) == d.stack+"_internal" {
				for _, v := range arr(attachment["Addresses"]) {
					ip, _, _ := strings.Cut(str(v), "/")
					addresses = append(addresses, net.JoinHostPort(ip, port))
				}
			}
		}
		if len(addresses) == before {
			fail("Cannot resolve every replica for acceptance")
		}
	}
	if len(addresses) == 0 {
		fail("Missing replica for acceptance")
	}
	return addresses
}
func unique(a []string) string {
	m := object{}
	for _, s := range a {
		m[s] = true
	}
	return strings.Join(keys(m), ",")
}
func (d *deployment) acceptance(final object, readinessOnly bool, snapshot swarmSnapshot) {
	addresses := d.addresses(snapshot.tasks["database-broker"], brokerPort(d.origin()))
	probe := []string{"probe", "--origin", d.origin(), "--ca-file", "/ca.pem", "--addresses", unique(addresses), "--max-wait", d.timeout.String()}
	var mounts []string
	if !readinessOnly {
		names := object{}
		for c := range d.tokens {
			names[c] = true
		}
		for _, c := range keys(names) {
			if apps[c] != nil {
				mounts = []string{"--secret", "source=" + d.tokens[c] + ",target=token,mode=0400"}
				probe = append(probe, "--token-file", "/run/secrets/token", "--client", c)
				break
			}
		}
	} else {
		probe = append(probe, "--readiness-only")
	}
	var ready []string
	for _, name := range []string{"access-gateway", "files", "notes", "chess", "chess-bot", "sudoku", "gomoku", "userkv", "planner", "collections", "watchtower", "devtools"} {
		s := obj(obj(final["services"])[name])
		if len(s) == 0 || str(obj(s["deploy"])["replicas"]) == "0" {
			continue
		}
		ready = append(ready, d.addresses(snapshot.tasks[name], "8080")...)
	}
	if len(ready) > 0 {
		probe = append(probe, "--ready-addresses", unique(ready))
	}
	d.helper = resourceName(d.prefix + "-probe-" + d.runID)
	d.helperKind = "probe"
	a := []string{"service", "create", "--detach=true", "--name", d.helper, "--constraint", "node.id==" + d.manager, "--restart-condition", "none", "--no-healthcheck", "--log-driver", "none", "--read-only", "--cap-drop", "ALL"}
	a = append(a, labelArgs(extend(d.owner, object{"kind": "probe", "run": d.runID}))...)
	a = append(a, "--network", d.stack+"_internal", "--entrypoint", "/broker-token", "--config", "source="+d.configs["ca"]+",target=/ca.pem")
	a = append(a, mounts...)
	a = append(a, str(obj(obj(final["services"])["database-broker"])["image"]))
	a = append(a, probe...)
	d.docker.call(a...)
	end := time.Now().Add(d.timeout)
	for time.Now().Before(end) {
		for _, id := range taskIDs(d, d.helper, false) {
			s := obj(d.task(id)["Status"])
			if str(s["State"]) == "complete" && str(obj(s["ContainerStatus"])["ExitCode"]) == "0" {
				d.removeHelper()
				return
			}
			if str(s["State"]) == "failed" || str(s["State"]) == "rejected" {
				fail("Broker enforcement acceptance failed")
			}
		}
		d.pause(time.Second)
	}
	fail("Broker enforcement acceptance deadline exceeded")
}
