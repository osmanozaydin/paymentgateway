// Bağımlılıksız test programı: dotnet run --project tests/PaymentGateway.Tests
using System.Net;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json.Nodes;
using PaymentGateway;

var fails = 0;
void Check(bool ok, string name) { Console.WriteLine((ok ? "ok   " : "FAIL ") + name); if (!ok) fails++; }

var h = new FakeHandler();
var pgw = new PaymentGatewayClient("pgw_test_x", "https://api.example/", new HttpClient(h));

h.Queue.Enqueue((HttpStatusCode.Created, "{\"id\":\"pay_1\",\"status\":\"requires_action\"}"));
var p = await pgw.Payments.CreateAsync(new { amount = 1000, description = "Sipariş" }, "k1");
Check((string?)p["id"] == "pay_1", "ödeme oluşturma yanıtı");
var c0 = h.Calls[0];
Check(c0.Method == "POST" && c0.Url == "https://api.example/v1/payments", "yol ve yöntem");
Check(c0.Headers["Authorization"] == "Bearer pgw_test_x" && c0.Headers["Idempotency-Key"] == "k1", "başlıklar");
Check((string?)JsonNode.Parse(c0.Body!)!["description"] == "Sipariş" && (int?)JsonNode.Parse(c0.Body!)!["amount"] == 1000, "gövde camelCase/UTF-8");

h.Calls.Clear();
h.Queue.Enqueue((HttpStatusCode.UnprocessableEntity, "{\"error\":{\"code\":\"validation_failed\",\"message\":\"Geçersiz\",\"details\":{\"amount\":\"zorunlu\"}}}"));
try
{
    await new PaymentGatewayClient("k", null, new HttpClient(h), 0).Payments.ListAsync(new Dictionary<string, string?> { ["status"] = "captured", ["limit"] = "5" });
    Check(false, "hata fırlatılmalı");
}
catch (PaymentGatewayException e)
{
    Check(e.Status == 422 && e.Code == "validation_failed" && e.Details["amount"] == "zorunlu", "hata nesnesi");
}
Check(h.Calls[0].Url == "https://api.paymentgateway.com.tr/v1/payments?status=captured&limit=5", "liste sorgusu");

h.Calls.Clear();
h.Queue.Enqueue((HttpStatusCode.ServiceUnavailable, "{}"));
h.Queue.Enqueue((0, "net"));
h.Queue.Enqueue((HttpStatusCode.Created, "{\"id\":\"cs_1\",\"url\":\"u\"}"));
var s = await pgw.CheckoutSessions.CreateAsync(new { amount = 5 });
Check((string?)s["id"] == "cs_1" && h.Calls.Count == 3, "5xx ve ağ hatası yeniden denenir");
Check(h.Calls.Select(x => x.Headers["Idempotency-Key"]).Distinct().Count() == 1, "yeniden denemede aynı anahtar");

var body = "{\"id\":\"evt_1\",\"type\":\"payment.captured\",\"data\":{\"id\":\"pay_1\"}}";
long t = 1700000000;
string Sig(string secret, string b) => Convert.ToHexString(new HMACSHA256(Encoding.UTF8.GetBytes(secret)).ComputeHash(Encoding.UTF8.GetBytes(t + "." + b))).ToLowerInvariant();
var sig = Sig("whsec", body);
var ev = Webhook.ConstructEvent(body, $"t={t},v1={sig}", "whsec", 300, t + 10);
Check((string?)ev["data"]!["id"] == "pay_1", "webhook doğrulama");
foreach (var (secret, now, b, i) in new[] { ("yanlis", t, body, 0), ("whsec", t + 301, body, 1), ("whsec", t, body + " ", 2) })
{
    try { Webhook.ConstructEvent(b, $"t={t},v1={sig}", secret, 300, now); Check(false, $"webhook red {i}"); }
    catch (WebhookSignatureException) { Check(true, $"webhook red {i}"); }
}
return fails == 0 ? 0 : 1;

record Call(string Method, string Url, Dictionary<string, string> Headers, string? Body);

class FakeHandler : HttpMessageHandler
{
    public Queue<(HttpStatusCode, string)> Queue { get; } = new();
    public List<Call> Calls { get; } = new();
    protected override async Task<HttpResponseMessage> SendAsync(HttpRequestMessage r, CancellationToken ct)
    {
        var headers = r.Headers.ToDictionary(x => x.Key, x => string.Join(",", x.Value));
        Calls.Add(new Call(r.Method.Method, r.RequestUri!.ToString(), headers, r.Content == null ? null : await r.Content.ReadAsStringAsync(ct)));
        var (code, text) = Queue.Count > 0 ? Queue.Dequeue() : (HttpStatusCode.OK, "{}");
        if (text == "net") throw new HttpRequestException("net");
        return new HttpResponseMessage(code) { Content = new StringContent(text, Encoding.UTF8, "application/json") };
    }
}
