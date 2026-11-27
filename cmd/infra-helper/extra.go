package main

import (
	"maps"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

type brokerBinding struct {
	service, variable, adapter, instance, client string
}

// Consume broker labels before deploying; applications receive only the resolved URI.
func extraBindings(doc object) []brokerBinding {
	var bindings []brokerBinding
	bindingPattern := regexp.MustCompile(`^(postgres|valkey|redis|dragonfly)/([a-z0-9_]{1,128})\?client=([a-z][a-z0-9_]{0,63})$`)
	variable := regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	for _, service := range keys(obj(doc["services"])) {
		s := obj(obj(doc["services"])[service])
		labels := obj(s["labels"])
		for _, key := range keys(labels) {
			env, found := strings.CutPrefix(key, label+"env.")
			if !found {
				continue
			}
			match := bindingPattern.FindStringSubmatch(str(labels[key]))
			if !variable.MatchString(env) || match == nil {
				fail("Invalid broker environment binding for " + service)
			}
			if _, exists := obj(s["environment"])[env]; exists {
				fail("Broker environment variable is already defined for " + service)
			}
			bindings = append(bindings, brokerBinding{service, env, match[1], match[2], match[3]})
			at(s, "environment")[env] = "validation"
			delete(labels, key)
		}
	}
	return bindings
}

func (d *deployment) executeExtra(check bool) {
	files, err := filepath.Glob("extra/*.yml")
	must(err)
	more, err := filepath.Glob("extra/*.yaml")
	must(err)
	files = append(files, more...)
	slices.Sort(files)
	if len(files) == 0 {
		fail("No extra YAML files found in extra/")
	}
	doc := d.compose(files...)
	bindings := extraBindings(doc)
	d.validateStack(doc)
	if check {
		return
	}
	d.announce("extra app preflight")
	info := obj(decode(d.docker.call("info", "--format", "{{json .Swarm}}")))
	if info["ControlAvailable"] != true || str(info["LocalNodeState"]) != "active" || str(info["NodeID"]) == "" {
		fail("Selected Docker context must reach an active Swarm manager")
	}
	d.manager = str(info["NodeID"])
	images := object{}
	for _, s := range obj(doc["services"]) {
		images[str(obj(s)["image"])] = true
	}
	if len(bindings) > 0 {
		images[d.fetchImage()] = true
	}
	for _, image := range keys(images) {
		d.docker.run(nil, false, 300*time.Second, "image", "pull", image)
	}
	defer d.cleanup()
	d.acquire()
	if len(bindings) > 0 {
		d.announce("fetch extra app database credentials")
		d.prepareExtraAuth(bindings)
		cid := d.startFetcher()
		for _, b := range bindings {
			value := d.fetchURI(cid, b)
			// The generated file is interpolated once more by docker stack deploy.
			at(obj(obj(doc["services"])[b.service]), "environment")[b.variable] = strings.ReplaceAll(value, "$", "$$")
		}
		d.removeHelper()
	}
	d.announce("extra app rollout")
	d.validateStack(doc)
	stackFile(doc, func(p string) { d.docker.call("stack", "deploy", "--with-registry-auth", "-c", p, d.stack) })
	d.converge(obj(doc["services"]))
}

func (d *deployment) fetchImage() string {
	image := d.setting("BROKER_FETCH_IMAGE", "")
	if image == "" {
		fail("Set BROKER_FETCH_IMAGE to a curl 8.3+ image")
	}
	return image
}

// Extra deployment uses credentials prepared by core deployment, never rotates them.
func (d *deployment) prepareExtraAuth(bindings []brokerBinding) {
	broker, enforced := d.previousBroker()
	if broker == nil || (d.mode == "token") != enforced {
		fail("Deploy the core stack with the selected broker authentication mode first")
	}
	if d.mode == "none" {
		return
	}
	if !regexp.MustCompile(`^https://[A-Za-z0-9.-]+(?::[0-9]+)?$`).MatchString(d.origin()) {
		fail("Production token discovery requires an exact HTTPS broker origin")
	}
	policy := readPublic(d.setting("BROKER_CLIENTS_FILE", "./broker-clients.yml"))
	if str(labels(broker)[label+"deployment"]) != d.identity || str(labels(broker)[label+"policy-sha256"]) != digest(policy) {
		fail("Deploy the selected broker policy with make deploy before deploying extras")
	}
	image := str(obj(obj(obj(broker["Spec"])["TaskTemplate"])["ContainerSpec"])["Image"])
	d.policy = obj(decode(d.docker.input(policy, "run", "--rm", "-i", "--network", "none", "--read-only", "--log-driver", "none", "--entrypoint", "/broker-token", image, "validate", "--policy", "-", "--deployment-id", d.identity)))
	key := str(d.policy["key_id"])
	master := d.docker.inspect("secret", resourceName(d.prefix+"-master-"+key))
	if master == nil {
		fail("Core broker master secret is missing")
	}
	own(master, extend(d.owner, object{"kind": "master", "key": key}))
	for _, b := range bindings {
		client := obj(obj(d.policy["clients"])[b.client])
		adapter := b.adapter
		if adapter == "redis" {
			adapter = "dragonfly"
		}
		allowed := false
		for _, grant := range arr(client["allow"]) {
			g := obj(grant)
			if str(g["adapter"]) == adapter && str(g["instance"]) == b.instance {
				allowed = true
			}
		}
		if client["enabled"] == false || !allowed {
			fail("Broker policy does not allow the binding for " + b.service)
		}
		generation := str(client["generation"])
		name := resourceName(d.prefix + "-" + key + "-" + b.client + "-g" + generation)
		token := d.docker.inspect("secret", name)
		if token == nil {
			fail("Deploy core broker tokens before deploying extras")
		}
		own(token, extend(d.owner, object{"kind": "token", "key": key, "client": b.client, "generation": generation, "master-id": str(master["ID"])}))
		d.tokens[b.client] = name
	}
	d.configs["ca"] = d.config("ca", readPublic(d.setting("BROKER_CA_FILE", "./pki/broker-ca.pem")))
}

func (d *deployment) startFetcher() string {
	d.helper = resourceName(d.prefix + "-fetch-" + d.runID)
	d.helperKind = "fetch"
	a := []string{"service", "create", "--detach=true", "--name", d.helper, "--constraint", "node.id==" + d.manager, "--restart-condition", "none", "--no-healthcheck", "--log-driver", "none", "--read-only", "--cap-drop", "ALL", "--user", "0:0", "--network", d.stack + "_internal"}
	a = append(a, labelArgs(extend(d.owner, object{"kind": "fetch", "run": d.runID}))...)
	for _, client := range slices.Sorted(maps.Keys(d.tokens)) {
		a = append(a, "--secret", "source="+d.tokens[client]+",target="+client+",mode=0400")
	}
	if d.mode == "token" {
		a = append(a, "--config", "source="+d.configs["ca"]+",target=/ca.pem")
	}
	a = append(a, "--entrypoint", "/bin/sleep", d.fetchImage(), "900")
	d.docker.call(a...)
	return d.waitHelper(d.manager)
}

func (d *deployment) fetchURI(cid string, b brokerBinding) string {
	origin := "http://database-broker:8080"
	if d.mode == "token" {
		origin = d.origin()
	}
	target := origin + "/v1/instances/" + b.adapter + "/" + b.instance + "/uri"
	a := []string{"exec", cid, "curl", "--silent", "--fail", "--connect-timeout", "3", "--max-time", "10", "--retry", "2", "--retry-connrefused", "--retry-max-time", "25", "--max-filesize", "4096", "--header", "Accept: text/uri-list", "--write-out", "\n%{http_code}"}
	if d.mode == "token" {
		// Match broker query authentication; curl reads and expands the mounted secret.
		target += "?client=" + b.client + "&token={{token:trim:url}}"
		a = append(a, "--proto", "=https", "--cacert", "/ca.pem", "--variable", "token@/run/secrets/"+b.client, "--expand-url")
	}
	a = append(a, target)
	raw := string(d.docker.run(nil, false, 40*time.Second, a...))
	end := strings.LastIndex(raw, "\n")
	if end < 0 || raw[end+1:] != "200" {
		fail("Broker credential fetch failed for " + b.service)
	}
	var value string
	for _, line := range strings.Split(raw[:end], "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if value != "" {
			fail("Broker returned multiple connection strings")
		}
		value = line
	}
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User == nil || strings.ContainsAny(value, "\x00\r\n") {
		fail("Broker returned an invalid connection string")
	}
	if (b.adapter == "postgres" && u.Scheme != "postgres" && u.Scheme != "postgresql") || (b.adapter != "postgres" && u.Scheme != "redis" && u.Scheme != "rediss") {
		fail("Broker returned an unexpected connection string scheme")
	}
	return value
}
