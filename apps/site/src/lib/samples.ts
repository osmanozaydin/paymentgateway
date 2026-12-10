import type { Snippet } from "@/components/code-tabs";

const API = "https://api.paymentgateway.com.tr";

/** Ödeme oluşturma isteği — 6 dilde. Kart bilgisi yalnızca PCI kapsamındaki sunucudan gönderilmelidir. */
export const createPayment: Snippet[] = [
  {
    lang: "curl", label: "cURL",
    code: `curl ${API}/v1/payments \\
  -H "Authorization: Bearer pgw_test_xxxxxxxx" \\
  -H "Idempotency-Key: siparis-1001" \\
  -H "Content-Type: application/json" \\
  -d '{
    "amount": 15990,
    "currency": "TRY",
    "installment": 3,
    "card": {
      "number": "4111111111111111",
      "expMonth": "12",
      "expYear": "2030",
      "cvv": "123",
      "holder": "ALI VELI"
    },
    "merchantOrderId": "1001",
    "description": "Siparis #1001",
    "customer": { "email": "ali@example.com", "ip": "203.0.113.7" },
    "returnUrl": "https://magaza.example/odeme/sonuc"
  }'`,
  },
  {
    lang: "node", label: "Node.js",
    code: `const res = await fetch("${API}/v1/payments", {
  method: "POST",
  headers: {
    Authorization: \`Bearer \${process.env.PGW_API_KEY}\`,
    "Idempotency-Key": "siparis-1001",
    "Content-Type": "application/json",
  },
  body: JSON.stringify({
    amount: 15990, // kuruş: 159,90 TL
    currency: "TRY",
    installment: 3,
    card: { number: "4111111111111111", expMonth: "12", expYear: "2030", cvv: "123", holder: "ALI VELI" },
    merchantOrderId: "1001",
    customer: { email: "ali@example.com", ip: "203.0.113.7" },
    returnUrl: "https://magaza.example/odeme/sonuc",
  }),
});
const payment = await res.json();
if (payment.status === "requires_action") {
  // müşteriyi bankaya yönlendirin: bkz. 3D Secure akışı
}`,
  },
  {
    lang: "php", label: "PHP",
    code: `<?php
$ch = curl_init("${API}/v1/payments");
curl_setopt_array($ch, [
    CURLOPT_POST => true,
    CURLOPT_RETURNTRANSFER => true,
    CURLOPT_HTTPHEADER => [
        "Authorization: Bearer " . getenv("PGW_API_KEY"),
        "Idempotency-Key: siparis-1001",
        "Content-Type: application/json",
    ],
    CURLOPT_POSTFIELDS => json_encode([
        "amount" => 15990,
        "currency" => "TRY",
        "installment" => 3,
        "card" => ["number" => "4111111111111111", "expMonth" => "12", "expYear" => "2030", "cvv" => "123", "holder" => "ALI VELI"],
        "merchantOrderId" => "1001",
        "customer" => ["email" => "ali@example.com", "ip" => "203.0.113.7"],
        "returnUrl" => "https://magaza.example/odeme/sonuc",
    ]),
]);
$payment = json_decode(curl_exec($ch), true);
curl_close($ch);`,
  },
  {
    lang: "python", label: "Python",
    code: `import os, requests

r = requests.post(
    "${API}/v1/payments",
    headers={
        "Authorization": f"Bearer {os.environ['PGW_API_KEY']}",
        "Idempotency-Key": "siparis-1001",
    },
    json={
        "amount": 15990,
        "currency": "TRY",
        "installment": 3,
        "card": {"number": "4111111111111111", "expMonth": "12", "expYear": "2030", "cvv": "123", "holder": "ALI VELI"},
        "merchantOrderId": "1001",
        "customer": {"email": "ali@example.com", "ip": "203.0.113.7"},
        "returnUrl": "https://magaza.example/odeme/sonuc",
    },
    timeout=40,
)
payment = r.json()`,
  },
  {
    lang: "csharp", label: "C#",
    code: `using System.Net.Http.Json;

var http = new HttpClient { BaseAddress = new Uri("${API}"), Timeout = TimeSpan.FromSeconds(40) };
http.DefaultRequestHeaders.Add("Authorization", $"Bearer {Environment.GetEnvironmentVariable("PGW_API_KEY")}");

var req = new HttpRequestMessage(HttpMethod.Post, "/v1/payments")
{
    Content = JsonContent.Create(new
    {
        amount = 15990,
        currency = "TRY",
        installment = 3,
        card = new { number = "4111111111111111", expMonth = "12", expYear = "2030", cvv = "123", holder = "ALI VELI" },
        merchantOrderId = "1001",
        customer = new { email = "ali@example.com", ip = "203.0.113.7" },
        returnUrl = "https://magaza.example/odeme/sonuc",
    }),
};
req.Headers.Add("Idempotency-Key", "siparis-1001");
var res = await http.SendAsync(req);
var payment = await res.Content.ReadFromJsonAsync<System.Text.Json.JsonElement>();`,
  },
  {
    lang: "go", label: "Go",
    code: `body, _ := json.Marshal(map[string]any{
	"amount": 15990, "currency": "TRY", "installment": 3,
	"card": map[string]string{"number": "4111111111111111", "expMonth": "12", "expYear": "2030", "cvv": "123", "holder": "ALI VELI"},
	"merchantOrderId": "1001",
	"customer":        map[string]string{"email": "ali@example.com", "ip": "203.0.113.7"},
	"returnUrl":       "https://magaza.example/odeme/sonuc",
})
req, _ := http.NewRequest("POST", "${API}/v1/payments", bytes.NewReader(body))
req.Header.Set("Authorization", "Bearer "+os.Getenv("PGW_API_KEY"))
req.Header.Set("Idempotency-Key", "siparis-1001")
req.Header.Set("Content-Type", "application/json")
res, err := (&http.Client{Timeout: 40 * time.Second}).Do(req)`,
  },
];

/** Webhook imza doğrulama — 6 dilde. */
export const verifyWebhook: Snippet[] = [
  {
    lang: "node", label: "Node.js",
    code: `import crypto from "node:crypto";

// rawBody: Buffer/string — JSON.parse ETMEDEN, gelen ham gövde
export function verify(rawBody, header, secret, toleranceSec = 300) {
  const parts = Object.fromEntries(header.split(",").map((p) => p.split("=")));
  const t = Number(parts.t);
  if (!t || Math.abs(Date.now() / 1000 - t) > toleranceSec) return false;
  const expected = crypto.createHmac("sha256", secret).update(\`\${t}.\${rawBody}\`).digest("hex");
  const a = Buffer.from(expected), b = Buffer.from(parts.v1 ?? "");
  return a.length === b.length && crypto.timingSafeEqual(a, b);
}`,
  },
  {
    lang: "php", label: "PHP",
    code: `<?php
function verify(string $rawBody, string $header, string $secret, int $tolerance = 300): bool {
    parse_str(str_replace(",", "&", $header), $p);
    $t = (int)($p["t"] ?? 0);
    if (!$t || abs(time() - $t) > $tolerance) return false;
    $expected = hash_hmac("sha256", $t . "." . $rawBody, $secret);
    return hash_equals($expected, $p["v1"] ?? "");
}
// $rawBody = file_get_contents("php://input");
// $header  = $_SERVER["HTTP_X_PGW_SIGNATURE"];`,
  },
  {
    lang: "python", label: "Python",
    code: `import hmac, hashlib, time

def verify(raw_body: bytes, header: str, secret: str, tolerance: int = 300) -> bool:
    parts = dict(p.split("=", 1) for p in header.split(","))
    t = int(parts.get("t", 0))
    if not t or abs(time.time() - t) > tolerance:
        return False
    expected = hmac.new(secret.encode(), f"{t}.".encode() + raw_body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(expected, parts.get("v1", ""))`,
  },
  {
    lang: "csharp", label: "C#",
    code: `using System.Security.Cryptography;
using System.Text;

static bool Verify(string rawBody, string header, string secret, int tolerance = 300)
{
    var parts = header.Split(',').Select(p => p.Split('=', 2)).ToDictionary(a => a[0], a => a[1]);
    if (!long.TryParse(parts.GetValueOrDefault("t"), out var t)) return false;
    if (Math.Abs(DateTimeOffset.UtcNow.ToUnixTimeSeconds() - t) > tolerance) return false;
    using var h = new HMACSHA256(Encoding.UTF8.GetBytes(secret));
    var expected = Convert.ToHexString(h.ComputeHash(Encoding.UTF8.GetBytes($"{t}.{rawBody}"))).ToLowerInvariant();
    return CryptographicOperations.FixedTimeEquals(Encoding.UTF8.GetBytes(expected), Encoding.UTF8.GetBytes(parts.GetValueOrDefault("v1") ?? ""));
}`,
  },
  {
    lang: "go", label: "Go",
    code: `func verify(rawBody []byte, header, secret string, tolerance time.Duration) bool {
	parts := map[string]string{}
	for _, p := range strings.Split(header, ",") {
		if k, v, ok := strings.Cut(p, "="); ok {
			parts[k] = v
		}
	}
	t, err := strconv.ParseInt(parts["t"], 10, 64)
	if err != nil || time.Since(time.Unix(t, 0)).Abs() > tolerance {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(m, "%d.", t)
	m.Write(rawBody)
	return hmac.Equal([]byte(hex.EncodeToString(m.Sum(nil))), []byte(parts["v1"]))
}`,
  },
];

export const continue3DS: Snippet[] = [
  {
    lang: "js", label: "JavaScript (tarayıcı)",
    code: `// nextAction: API yanıtındaki payment.nextAction (sunucunuz tarayıcıya iletir)
function continue3DS(next) {
  if (next.kind === "form") {
    const f = document.createElement("form");
    f.method = next.method || "POST";
    f.action = next.action;
    for (const [k, v] of Object.entries(next.fields || {})) {
      const i = document.createElement("input");
      i.type = "hidden"; i.name = k; i.value = v;
      f.appendChild(i);
    }
    document.body.appendChild(f);
    f.submit();
  } else {
    window.location.assign(next.url); // "redirect" ve "html" türleri
  }
}`,
  },
];
