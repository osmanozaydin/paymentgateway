using System;
using System.Collections.Generic;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json.Nodes;

namespace PaymentGateway
{
    public sealed class WebhookSignatureException : Exception
    {
        public WebhookSignatureException(string message) : base(message) { }
    }

    public static class Webhook
    {
        /// <summary>
        /// X-Pgw-Signature başlığını (t=&lt;unix&gt;,v1=&lt;hex&gt;) doğrular ve olayı döner. Gövdeyi ham haliyle verin
        /// (ASP.NET Core: <c>await new StreamReader(Request.Body).ReadToEndAsync()</c>).
        /// </summary>
        public static JsonObject ConstructEvent(string payload, string? signatureHeader, string secret, int toleranceSeconds = 300, long? now = null)
        {
            if (string.IsNullOrEmpty(signatureHeader)) throw new WebhookSignatureException("imza başlığı yok");
            string t = "";
            var sigs = new List<string>();
            foreach (var part in signatureHeader!.Split(','))
            {
                var kv = part.Trim().Split(new[] { '=' }, 2);
                if (kv.Length != 2) continue;
                if (kv[0] == "t") t = kv[1];
                else if (kv[0] == "v1" && kv[1].Length > 0) sigs.Add(kv[1]);
            }
            if (!long.TryParse(t, out var ts) || sigs.Count == 0) throw new WebhookSignatureException("imza başlığı hatalı");
            var current = now ?? DateTimeOffset.UtcNow.ToUnixTimeSeconds();
            if (Math.Abs(current - ts) > toleranceSeconds) throw new WebhookSignatureException("imza zaman aşımına uğramış");

            string want;
            using (var h = new HMACSHA256(Encoding.UTF8.GetBytes(secret)))
            {
                var mac = h.ComputeHash(Encoding.UTF8.GetBytes(t + "." + payload));
                var sb = new StringBuilder(mac.Length * 2);
                foreach (var b in mac) sb.Append(b.ToString("x2"));
                want = sb.ToString();
            }
            var ok = false;
            foreach (var s in sigs) ok |= FixedEquals(want, s);
            if (!ok) throw new WebhookSignatureException("imza doğrulanamadı");
            return JsonNode.Parse(payload) as JsonObject ?? throw new WebhookSignatureException("gövde JSON nesnesi değil");
        }

        private static bool FixedEquals(string a, string b)
        {
            if (a.Length != b.Length) return false;
            var diff = 0;
            for (var i = 0; i < a.Length; i++) diff |= a[i] ^ b[i];
            return diff == 0;
        }
    }
}
