using System;
using System.Collections.Generic;
using System.Linq;
using System.Net.Http;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;
using System.Threading;
using System.Threading.Tasks;

namespace PaymentGateway
{
    /// <summary>
    /// PaymentGateway .NET istemcisi. Tutarlar kuruş (en küçük birim) cinsindendir; yanıtlar <see cref="JsonObject"/> olarak döner.
    /// <code>
    /// var pgw = new PaymentGatewayClient(Environment.GetEnvironmentVariable("PGW_API_KEY")!);
    /// var s = await pgw.CheckoutSessions.CreateAsync(new { amount = 125000, currency = "TRY", returnUrl = "https://..." });
    /// var url = (string)s["url"]!;
    /// </code>
    /// </summary>
    public sealed class PaymentGatewayClient
    {
        public const string Version = "0.1.0";
        public const string DefaultBaseUrl = "https://api.paymentgateway.com.tr";

        private static readonly HttpClient SharedHttp = new HttpClient { Timeout = TimeSpan.FromSeconds(60) };
        private static readonly JsonSerializerOptions JsonOpts = new JsonSerializerOptions { PropertyNamingPolicy = JsonNamingPolicy.CamelCase };

        private readonly string _apiKey;
        private readonly string _baseUrl;
        private readonly HttpClient _http;
        private readonly int _maxRetries;

        public Payments Payments { get; }
        public CheckoutSessions CheckoutSessions { get; }
        public Cards Cards { get; }
        public Recurring Recurring { get; }
        public Bins Bins { get; }

        /// <param name="apiKey">Panelden alınan API anahtarı (pgw_test_… / pgw_live_…).</param>
        /// <param name="baseUrl">Varsayılan: https://api.paymentgateway.com.tr</param>
        /// <param name="maxRetries">Ağ hatası, 429 ve 5xx yanıtlarında yeniden deneme sayısı.</param>
        /// <param name="httpClient">Kendi HttpClient'ınız (IHttpClientFactory ile). Verilmezse paylaşılan bir örnek kullanılır.</param>
        public PaymentGatewayClient(string apiKey, string? baseUrl = null, HttpClient? httpClient = null, int maxRetries = 2)
        {
            if (string.IsNullOrEmpty(apiKey)) throw new ArgumentException("PaymentGateway: API anahtarı gerekli", nameof(apiKey));
            _apiKey = apiKey;
            _baseUrl = (baseUrl ?? DefaultBaseUrl).TrimEnd('/');
            _http = httpClient ?? SharedHttp;
            _maxRetries = maxRetries;
            Payments = new Payments(this);
            CheckoutSessions = new CheckoutSessions(this);
            Cards = new Cards(this);
            Recurring = new Recurring(this);
            Bins = new Bins(this);
        }

        /// <summary>Düşük seviyeli istek. <paramref name="body"/> anonim nesne, sözlük ya da JsonNode olabilir.</summary>
        public async Task<JsonObject> RequestAsync(HttpMethod method, string path, object? body = null,
            IDictionary<string, string?>? query = null, string? idempotencyKey = null, CancellationToken ct = default)
        {
            var url = _baseUrl + path;
            if (query != null)
            {
                var q = string.Join("&", query.Where(kv => !string.IsNullOrEmpty(kv.Value))
                    .Select(kv => Uri.EscapeDataString(kv.Key) + "=" + Uri.EscapeDataString(kv.Value!)));
                if (q.Length > 0) url += "?" + q;
            }
            var payload = body == null ? null : JsonSerializer.Serialize(body, JsonOpts);
            if (idempotencyKey == null && method == HttpMethod.Post) idempotencyKey = Guid.NewGuid().ToString();

            for (var attempt = 0; ; attempt++)
            {
                using var req = new HttpRequestMessage(method, url);
                req.Headers.TryAddWithoutValidation("Authorization", "Bearer " + _apiKey);
                req.Headers.TryAddWithoutValidation("Accept", "application/json");
                req.Headers.TryAddWithoutValidation("User-Agent", "pgw-dotnet/" + Version);
                if (idempotencyKey != null) req.Headers.TryAddWithoutValidation("Idempotency-Key", idempotencyKey);
                if (payload != null) req.Content = new StringContent(payload, Encoding.UTF8, "application/json");

                HttpResponseMessage res;
                try
                {
                    res = await _http.SendAsync(req, ct).ConfigureAwait(false);
                }
                catch (Exception e) when (e is HttpRequestException || (e is TaskCanceledException && !ct.IsCancellationRequested))
                {
                    if (attempt < _maxRetries) { await Task.Delay(Backoff(attempt), ct).ConfigureAwait(false); continue; }
                    throw new PaymentGatewayConnectionException("PaymentGateway API'ye ulaşılamadı", e);
                }
                using (res)
                {
                    var status = (int)res.StatusCode;
                    if ((status >= 500 || status == 429) && attempt < _maxRetries)
                    {
                        await Task.Delay(Backoff(attempt), ct).ConfigureAwait(false);
                        continue;
                    }
                    var text = res.Content == null ? "" : await res.Content.ReadAsStringAsync().ConfigureAwait(false);
                    JsonNode? node = null;
                    try { node = string.IsNullOrEmpty(text) ? null : JsonNode.Parse(text); } catch (JsonException) { }
                    if (status < 200 || status >= 300)
                    {
                        var err = node?["error"] as JsonObject;
                        var details = new Dictionary<string, string>();
                        if (err?["details"] is JsonObject d)
                            foreach (var kv in d) details[kv.Key] = kv.Value?.ToString() ?? "";
                        throw new PaymentGatewayException(status, err?["code"]?.GetValue<string>() ?? "http_" + status,
                            err?["message"]?.GetValue<string>() ?? (text.Length > 0 ? text : "HTTP " + status), details);
                    }
                    return node as JsonObject ?? new JsonObject();
                }
            }
        }

        private static TimeSpan Backoff(int attempt) =>
            TimeSpan.FromMilliseconds(Math.Min(2000, 300 * Math.Pow(2, attempt)) + new Random().Next(100));

        internal static string Id(string v) => Uri.EscapeDataString(v);
    }

    /// <summary>API'nin döndüğü hata. Code makine tarafından okunabilir; Details alan bazlı doğrulama hatalarıdır.</summary>
    public sealed class PaymentGatewayException : Exception
    {
        public int Status { get; }
        public string Code { get; }
        public IReadOnlyDictionary<string, string> Details { get; }
        public PaymentGatewayException(int status, string code, string message, IReadOnlyDictionary<string, string> details) : base(message)
        {
            Status = status; Code = code; Details = details;
        }
    }

    /// <summary>Ağ hatası / zaman aşımı. İstek sunucuya ulaşmış olabilir: aynı Idempotency-Key ile tekrar deneyin.</summary>
    public sealed class PaymentGatewayConnectionException : Exception
    {
        public PaymentGatewayConnectionException(string message, Exception inner) : base(message, inner) { }
    }

    public abstract class Resource
    {
        protected readonly PaymentGatewayClient C;
        protected Resource(PaymentGatewayClient c) { C = c; }
        protected static object? Amount(long? amount) => amount.HasValue ? new { amount = amount.Value } : new { };
    }

    public sealed class Payments : Resource
    {
        internal Payments(PaymentGatewayClient c) : base(c) { }
        /// <summary>3D'de status "requires_action" ve nextAction döner; müşteriyi oraya yönlendirin.</summary>
        public Task<JsonObject> CreateAsync(object request, string? idempotencyKey = null, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Post, "/v1/payments", request, null, idempotencyKey, ct);
        public Task<JsonObject> GetAsync(string id, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Get, "/v1/payments/" + PaymentGatewayClient.Id(id), ct: ct);
        public Task<JsonObject> ListAsync(IDictionary<string, string?>? query = null, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Get, "/v1/payments", null, query, ct: ct);
        public Task<JsonObject> CaptureAsync(string id, long? amount = null, string? idempotencyKey = null, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Post, $"/v1/payments/{PaymentGatewayClient.Id(id)}/capture", Amount(amount), null, idempotencyKey, ct);
        public Task<JsonObject> CancelAsync(string id, string? idempotencyKey = null, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Post, $"/v1/payments/{PaymentGatewayClient.Id(id)}/cancel", new { }, null, idempotencyKey, ct);
        public Task<JsonObject> RefundAsync(string id, long? amount = null, string? idempotencyKey = null, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Post, $"/v1/payments/{PaymentGatewayClient.Id(id)}/refund", Amount(amount), null, idempotencyKey, ct);
        /// <summary>Bankadan güncel durumu sorgular.</summary>
        public Task<JsonObject> QueryAsync(string id, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Post, $"/v1/payments/{PaymentGatewayClient.Id(id)}/query", new { }, ct: ct);
    }

    public sealed class CheckoutSessions : Resource
    {
        internal CheckoutSessions(PaymentGatewayClient c) : base(c) { }
        /// <summary>Barındırılan ödeme sayfası oluşturur; müşteriyi "url" adresine yönlendirin.</summary>
        public Task<JsonObject> CreateAsync(object request, string? idempotencyKey = null, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Post, "/v1/checkout/sessions", request, null, idempotencyKey, ct);
        public Task<JsonObject> GetAsync(string id, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Get, "/v1/checkout/sessions/" + PaymentGatewayClient.Id(id), ct: ct);
    }

    public sealed class Cards : Resource
    {
        internal Cards(PaymentGatewayClient c) : base(c) { }
        public Task<JsonObject> CreateAsync(object request, string? idempotencyKey = null, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Post, "/v1/cards", request, null, idempotencyKey, ct);
        public Task<JsonObject> ListAsync(IDictionary<string, string?>? query = null, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Get, "/v1/cards", null, query, ct: ct);
        public Task<JsonObject> GetAsync(string id, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Get, "/v1/cards/" + PaymentGatewayClient.Id(id), ct: ct);
        public Task<JsonObject> DeleteAsync(string id, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Delete, "/v1/cards/" + PaymentGatewayClient.Id(id), ct: ct);
    }

    public sealed class Recurring : Resource
    {
        private static readonly HttpMethod Patch = new HttpMethod("PATCH");
        internal Recurring(PaymentGatewayClient c) : base(c) { }
        public Task<JsonObject> CreateAsync(object request, string? idempotencyKey = null, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Post, "/v1/recurring", request, null, idempotencyKey, ct);
        public Task<JsonObject> ListAsync(IDictionary<string, string?>? query = null, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Get, "/v1/recurring", null, query, ct: ct);
        public Task<JsonObject> GetAsync(string id, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Get, "/v1/recurring/" + PaymentGatewayClient.Id(id), ct: ct);
        public Task<JsonObject> UpdateAsync(string id, object changes, CancellationToken ct = default) =>
            C.RequestAsync(Patch, "/v1/recurring/" + PaymentGatewayClient.Id(id), changes, ct: ct);
        public Task<JsonObject> PauseAsync(string id, CancellationToken ct = default) => Action(id, "pause", ct);
        public Task<JsonObject> ResumeAsync(string id, CancellationToken ct = default) => Action(id, "resume", ct);
        public Task<JsonObject> CancelAsync(string id, CancellationToken ct = default) => Action(id, "cancel", ct);
        private Task<JsonObject> Action(string id, string a, CancellationToken ct) =>
            C.RequestAsync(HttpMethod.Post, $"/v1/recurring/{PaymentGatewayClient.Id(id)}/{a}", new { }, ct: ct);
    }

    public sealed class Bins : Resource
    {
        internal Bins(PaymentGatewayClient c) : base(c) { }
        public Task<JsonObject> GetAsync(string bin, CancellationToken ct = default) =>
            C.RequestAsync(HttpMethod.Get, "/v1/bins/" + PaymentGatewayClient.Id(bin), ct: ct);
    }
}
