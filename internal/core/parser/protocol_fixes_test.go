package parser_test

import (
	"strings"
	"testing"

	"github.com/arisvia/cyrene-subrefine/internal/core/emitter"
	"github.com/arisvia/cyrene-subrefine/internal/core/model"
	"github.com/arisvia/cyrene-subrefine/internal/core/parser"
)

func TestMalformedURINoUserinfoDoesNotPanic(t *testing.T) {
	bad := []string{
		"vless://1.2.3.4:443?security=tls",
		"trojan://1.2.3.4:443?sni=example.com",
		"anytls://1.2.3.4:443?sni=example.com",
		"hy2://1.2.3.4:443?sni=example.com",
		"tuic://1.2.3.4:443?sni=example.com",
	}
	for _, raw := range bad {
		if _, err := parser.ParseURI(raw); err == nil {
			t.Fatalf("ParseURI(%q) expected error, got nil", raw)
		}
	}
}

func TestStandardWireGuardAndClashReservedIPv6(t *testing.T) {
	raw := "wireguard://privKey%2B1%3D@162.159.192.1:2408?publickey=pubKey%2B2%3D&address=172.16.0.2%2F32,2606:4700:110::2%2F128&reserved=12,34,56&mtu=1280&presharedkey=psk1#WARP"
	n, err := parser.ParseURI(raw)
	if err != nil {
		t.Fatalf("ParseURI: %v", err)
	}
	if n.PrivateKey != "privKey+1=" || n.PeerPubKey != "pubKey+2=" {
		t.Fatalf("keys mismatch: priv=%q pub=%q", n.PrivateKey, n.PeerPubKey)
	}
	if len(n.LocalAddr) != 2 || n.LocalAddr[0] != "172.16.0.2/32" || n.LocalAddr[1] != "2606:4700:110::2/128" {
		t.Fatalf("local addr mismatch: %v", n.LocalAddr)
	}
	if len(n.Reserved) != 3 || n.Reserved[0] != 12 || n.Reserved[1] != 34 || n.Reserved[2] != 56 {
		t.Fatalf("reserved mismatch: %v", n.Reserved)
	}

	clashBytes, err := emitter.ToClashYAML([]*model.ProxyNode{n})
	if err != nil {
		t.Fatalf("ToClashYAML: %v", err)
	}
	clashStr := string(clashBytes)
	for _, want := range []string{"ip: 172.16.0.2/32", "ipv6: 2606:4700:110::2/128", "pre-shared-key: psk1", "reserved:"} {
		if !strings.Contains(clashStr, want) {
			t.Fatalf("clash missing %q:\n%s", want, clashStr)
		}
	}
	reparsed, err := parser.ParseClash(clashBytes)
	if err != nil || len(reparsed) != 1 {
		t.Fatalf("ParseClash: %v %v", err, reparsed)
	}
	if len(reparsed[0].LocalAddr) != 2 || len(reparsed[0].Reserved) != 3 || reparsed[0].PreSharedKey != "psk1" {
		t.Fatalf("clash round-trip lost WG fields: %+v", reparsed[0])
	}

	uriOut, err := emitter.ToURI(reparsed[0])
	if err != nil {
		t.Fatalf("ToURI: %v", err)
	}
	n2, err := parser.ParseURI(uriOut)
	if err != nil || n2.PrivateKey != "privKey+1=" || n2.PeerPubKey != "pubKey+2=" || len(n2.Reserved) != 3 {
		t.Fatalf("URI round-trip mismatch: %v %+v (uri=%s)", err, n2, uriOut)
	}
}

func TestAnyTLSAndTUICCrossFormatParsing(t *testing.T) {
	anyNode := &model.ProxyNode{
		Tag: "Any-1", Type: model.ProtoAnyTLS, Server: "any.example.com", Port: 443,
		Password: "pw with space:colon", Security: model.SecurityTLS, ServerName: "sni.example.com",
		Insecure: true, ALPN: []string{"h2", "http/1.1"}, Fingerprint: "chrome", Detour: "WARP",
	}
	tuicNode := &model.ProxyNode{
		Tag: "TUIC-1", Type: model.ProtoTUIC, Server: "tuic.example.com", Port: 8443,
		UUID: "11111111-2222-3333-4444-555555555555", Password: "tpw",
		Security: model.SecurityTLS, ServerName: "tuic.example.com", Insecure: true,
		DisableSNI: true, ALPN: []string{"h3"}, CongestionControl: "bbr",
		UDPRelayMode: "native", ZeroRTTHandshake: true, Detour: "Relay",
	}

	// Clash round-trip
	clashYAML, err := emitter.ToClashYAML([]*model.ProxyNode{anyNode, tuicNode})
	if err != nil {
		t.Fatalf("ToClashYAML: %v", err)
	}
	fromClash, err := parser.ParseClash(clashYAML)
	if err != nil || len(fromClash) != 2 {
		t.Fatalf("ParseClash: err=%v len=%d\n%s", err, len(fromClash), clashYAML)
	}
	if fromClash[0].Type != model.ProtoAnyTLS || fromClash[0].Password != anyNode.Password || fromClash[0].Detour != "WARP" {
		t.Fatalf("clash anytls mismatch: %+v", fromClash[0])
	}
	if fromClash[1].Type != model.ProtoTUIC || fromClash[1].CongestionControl != "bbr" || !fromClash[1].DisableSNI || !fromClash[1].ZeroRTTHandshake || fromClash[1].Detour != "Relay" {
		t.Fatalf("clash tuic mismatch: %+v", fromClash[1])
	}

	// sing-box round-trip
	sbJSON, err := emitter.ToSingboxJSON(fromClash)
	if err != nil {
		t.Fatalf("ToSingboxJSON: %v", err)
	}
	fromSB, err := parser.ParseSingbox(sbJSON)
	if err != nil || len(fromSB) != 2 {
		t.Fatalf("ParseSingbox: err=%v len=%d\n%s", err, len(fromSB), sbJSON)
	}
	if fromSB[0].Type != model.ProtoAnyTLS || fromSB[0].Password != anyNode.Password || !fromSB[0].Insecure || fromSB[0].Detour != "WARP" {
		t.Fatalf("singbox anytls mismatch: %+v", fromSB[0])
	}
	if fromSB[1].Type != model.ProtoTUIC || fromSB[1].UUID != tuicNode.UUID || fromSB[1].CongestionControl != "bbr" || !fromSB[1].DisableSNI || !fromSB[1].ZeroRTTHandshake {
		t.Fatalf("singbox tuic mismatch: %+v", fromSB[1])
	}

	// URI round-trip (ensures space/colon in password not mangled with '+')
	for _, node := range fromSB {
		u, err := emitter.ToURI(node)
		if err != nil {
			t.Fatalf("ToURI(%s): %v", node.Type, err)
		}
		if strings.Contains(strings.SplitN(u, "#", 2)[0], "+") {
			t.Fatalf("URI authority must not contain '+' for space: %s", u)
		}
		re, err := parser.ParseURI(u)
		if err != nil {
			t.Fatalf("ParseURI(%s): %v", u, err)
		}
		if re.Password != node.Password {
			t.Fatalf("password round-trip mismatch: got %q want %q", re.Password, node.Password)
		}
	}
}

func TestShadowsocks2022AndPluginConversion(t *testing.T) {
	// Plain userinfo with multiple colons (SS2022) + obfs-local plugin
	raw := "ss://2022-blake3-aes-128-gcm:k1%3Ak2@1.2.3.4:443/?plugin=obfs-local%3Bobfs%3Dtls%3Bobfs-host%3Dbing.com#SS2022"
	n, err := parser.ParseURI(raw)
	if err != nil {
		t.Fatalf("ParseURI: %v", err)
	}
	if n.Method != "2022-blake3-aes-128-gcm" || n.Password != "k1:k2" {
		t.Fatalf("ss2022 creds corrupted: method=%q pass=%q", n.Method, n.Password)
	}
	if n.Plugin != "obfs-local" || n.PluginOpts["mode"] != "tls" || n.PluginOpts["host"] != "bing.com" {
		t.Fatalf("plugin mismatch: %q %v", n.Plugin, n.PluginOpts)
	}

	// Literal colon in plain userinfo password
	nColon, err := parser.ParseURI("ss://2022-blake3-aes-128-gcm:k1:k2@1.2.3.4:443#Colon")
	if err != nil || nColon.Password != "k1:k2" {
		t.Fatalf("plain colon password corrupted: err=%v pass=%q", err, nColon.Password)
	}

	// Clash uses plugin: obfs + plugin-opts: {mode, host}
	clashYAML, err := emitter.ToClashYAML([]*model.ProxyNode{n})
	if err != nil {
		t.Fatalf("ToClashYAML: %v", err)
	}
	s := string(clashYAML)
	if !strings.Contains(s, "plugin: obfs") || !strings.Contains(s, "mode: tls") || !strings.Contains(s, "host: bing.com") {
		t.Fatalf("clash ss plugin wrong:\n%s", s)
	}
	fromClash, err := parser.ParseClash(clashYAML)
	if err != nil || len(fromClash) != 1 || fromClash[0].Plugin != "obfs-local" {
		t.Fatalf("ParseClash ss plugin lost: %v %+v", err, fromClash)
	}

	// sing-box uses plugin: obfs-local + plugin_opts: "obfs=tls;obfs-host=bing.com"
	sbJSON, err := emitter.ToSingboxJSON(fromClash)
	if err != nil {
		t.Fatalf("ToSingboxJSON: %v", err)
	}
	if !strings.Contains(string(sbJSON), `"plugin": "obfs-local"`) || !strings.Contains(string(sbJSON), `"plugin_opts": "obfs-host=bing.com;obfs=tls"`) {
		t.Fatalf("singbox ss plugin wrong:\n%s", sbJSON)
	}
}

func TestTrojanVLESSVMessHy2Fidelity(t *testing.T) {
	// 1. Trojan WS with Host + gRPC + ALPN + insecure=true
	tr, err := parser.ParseURI("trojan://pw@tr.example.com:443?type=ws&host=cdn.example.com&path=%2Fws%3Fed%3D2048&alpn=h2,http/1.1&insecure=true#TR")
	if err != nil {
		t.Fatalf("parse trojan: %v", err)
	}
	if !tr.Insecure || tr.Path != "/ws" || tr.MaxEarlyData != 2048 || tr.Host != "cdn.example.com" || len(tr.ALPN) != 2 {
		t.Fatalf("trojan parsed wrong: %+v", tr)
	}
	trClash, _ := emitter.ToClashYAML([]*model.ProxyNode{tr})
	if !strings.Contains(string(trClash), "Host: cdn.example.com") || !strings.Contains(string(trClash), "max-early-data: 2048") {
		t.Fatalf("clash trojan lost ws host/ed:\n%s", trClash)
	}
	trSB, _ := emitter.ToSingboxJSON([]*model.ProxyNode{tr})
	if !strings.Contains(string(trSB), `"max_early_data": 2048`) || !strings.Contains(string(trSB), `"Host": "cdn.example.com"`) {
		t.Fatalf("singbox trojan lost ws host/ed:\n%s", trSB)
	}

	// 2. VLESS insecure + ALPN + HTTP transport
	vl, err := parser.ParseURI("vless://11111111-2222-3333-4444-555555555555@vl.example.com:443?type=http&host=h.example.com&path=/api&security=tls&alpn=h2&allowInsecure=1#VL")
	if err != nil {
		t.Fatalf("parse vless: %v", err)
	}
	if !vl.Insecure || len(vl.ALPN) != 1 || vl.ALPN[0] != "h2" {
		t.Fatalf("vless parsed wrong: %+v", vl)
	}
	vlSB, _ := emitter.ToSingboxJSON([]*model.ProxyNode{vl})
	if !strings.Contains(string(vlSB), `"host": [`) {
		t.Fatalf("singbox http transport must emit host array:\n%s", vlSB)
	}
	vlClash, _ := emitter.ToClashYAML([]*model.ProxyNode{vl})
	if !strings.Contains(string(vlClash), "skip-cert-verify: true") || !strings.Contains(string(vlClash), "- h2") {
		t.Fatalf("clash vless lost insecure/alpn:\n%s", vlClash)
	}

	// 3. VMess alterId + cipher + gRPC
	vmClashIn := []byte("proxies:\n  - name: VM-gRPC\n    type: vmess\n    server: vm.example.com\n    port: 443\n    uuid: 22222222-3333-4444-5555-666666666666\n    alterId: 4\n    cipher: aes-128-gcm\n    tls: true\n    skip-cert-verify: true\n    network: grpc\n    grpc-opts:\n      grpc-service-name: mygrpc\n")
	vmNodes, err := parser.ParseClash(vmClashIn)
	if err != nil || len(vmNodes) != 1 {
		t.Fatalf("parse clash vmess: %v %v", err, vmNodes)
	}
	if vmNodes[0].AlterID != 4 || vmNodes[0].Cipher != "aes-128-gcm" || vmNodes[0].ServiceName != "mygrpc" || !vmNodes[0].Insecure {
		t.Fatalf("vmess fields lost: %+v", vmNodes[0])
	}
	vmSB, _ := emitter.ToSingboxJSON(vmNodes)
	if !strings.Contains(string(vmSB), `"alter_id": 4`) || !strings.Contains(string(vmSB), `"security": "aes-128-gcm"`) || !strings.Contains(string(vmSB), `"service_name": "mygrpc"`) {
		t.Fatalf("singbox vmess lost fields:\n%s", vmSB)
	}
	vmURI, _ := emitter.ToURI(vmNodes[0])
	vmReparsed, err := parser.ParseURI(vmURI)
	if err != nil || vmReparsed.AlterID != 4 || vmReparsed.Cipher != "aes-128-gcm" || vmReparsed.ServiceName != "mygrpc" || !vmReparsed.Insecure {
		t.Fatalf("vmess URI round-trip lost fields: %v %+v", err, vmReparsed)
	}

	// 4. Hysteria2 port hopping + Gbps bandwidth
	hyClashIn := []byte("proxies:\n  - name: Hy2\n    type: hysteria2\n    server: hy.example.com\n    ports: 20000-30000\n    hop-interval: 30\n    password: p\n    up: 1 Gbps\n    down: 200 Mbps\n    alpn: [h3]\n")
	hyNodes, err := parser.ParseClash(hyClashIn)
	if err != nil || len(hyNodes) != 1 {
		t.Fatalf("parse clash hy2: %v %v", err, hyNodes)
	}
	if hyNodes[0].UpMbps != 1000 || hyNodes[0].DownMbps != 200 || hyNodes[0].Ports != "20000-30000" || hyNodes[0].Port != 20000 {
		t.Fatalf("hy2 parsed wrong: %+v", hyNodes[0])
	}
	hySB, _ := emitter.ToSingboxJSON(hyNodes)
	if strings.Contains(string(hySB), `"server_port"`) || !strings.Contains(string(hySB), `"server_ports"`) || !strings.Contains(string(hySB), `"hop_interval": "30s"`) {
		t.Fatalf("singbox hy2 server_ports wrong:\n%s", hySB)
	}
}

func TestParseSubscriptionStripsUTF8BOM(t *testing.T) {
	bomPayload := append([]byte{0xEF, 0xBB, 0xBF}, []byte("trojan://pw@1.2.3.4:443#BOMNode\n")...)
	nodes, err := parser.ParseSubscription(bomPayload)
	if err != nil || len(nodes) != 1 || nodes[0].Tag != "BOMNode" {
		t.Fatalf("BOM subscription parse failed: err=%v nodes=%+v", err, nodes)
	}
}

func TestTrojanSecurityNoneSingboxRoundTrip(t *testing.T) {
	orig, err := parser.ParseURI("trojan://pw@1.2.3.4:443?security=none#PlainTrojan")
	if err != nil {
		t.Fatalf("ParseURI: %v", err)
	}
	if orig.Security != model.SecurityNone {
		t.Fatalf("Security = %q, want %q", orig.Security, model.SecurityNone)
	}
	sbJSON, err := emitter.ToSingboxJSON([]*model.ProxyNode{orig})
	if err != nil {
		t.Fatalf("ToSingboxJSON: %v", err)
	}
	if strings.Contains(string(sbJSON), `"tls"`) {
		t.Fatalf("security=none trojan unexpectedly emitted tls block:\n%s", sbJSON)
	}
	reparsed, err := parser.ParseSingbox(sbJSON)
	if err != nil || len(reparsed) != 1 {
		t.Fatalf("ParseSingbox: err=%v len=%d", err, len(reparsed))
	}
	if reparsed[0].Security != model.SecurityNone {
		t.Fatalf("sing-box round-trip upgraded security=none to %q", reparsed[0].Security)
	}
	uriOut, err := emitter.ToURI(reparsed[0])
	if err != nil || !strings.Contains(uriOut, "security=none") {
		t.Fatalf("URI output lost security=none: err=%v uri=%s", err, uriOut)
	}
}
