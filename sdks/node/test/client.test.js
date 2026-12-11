import { test } from "node:test";
import assert from "node:assert/strict";
import { createHmac } from "node:crypto";
import { PaymentGateway, PaymentGatewayError, constructEvent, WebhookSignatureError } from "../dist/index.js";

function fake(responses) {
  const calls = [];
  const f = async (url, init) => {
    calls.push({ url, init });
    const r = responses.shift() ?? { status: 200, body: {} };
    if (r.throw) throw new Error("net");
    return new Response(JSON.stringify(r.body), { status: r.status, headers: { "Content-Type": "application/json" } });
  };
  return { f, calls };
}

test("ödeme oluşturma: yol, başlıklar, gövde", async () => {
  const { f, calls } = fake([{ status: 201, body: { id: "pay_1", status: "requires_action" } }]);
  const pgw = new PaymentGateway("pgw_test_x", { fetch: f, baseUrl: "https://api.example/" });
  const p = await pgw.payments.create({ amount: 1000, card: { number: "4242", expMonth: "12", expYear: "2030", cvv: "123", holder: "A" } }, { idempotencyKey: "k1" });
  assert.equal(p.id, "pay_1");
  assert.equal(calls[0].url, "https://api.example/v1/payments");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.headers.Authorization, "Bearer pgw_test_x");
  assert.equal(calls[0].init.headers["Idempotency-Key"], "k1");
  assert.equal(JSON.parse(calls[0].init.body).amount, 1000);
});

test("liste sorgusu ve hata nesnesi", async () => {
  const { f, calls } = fake([{ status: 422, body: { error: { code: "validation_failed", message: "Geçersiz", details: { amount: "zorunlu" } } } }]);
  const pgw = new PaymentGateway("k", { fetch: f, maxRetries: 0 });
  await assert.rejects(pgw.payments.list({ status: "captured", limit: 5 }), (e) => {
    assert.ok(e instanceof PaymentGatewayError);
    assert.equal(e.status, 422); assert.equal(e.code, "validation_failed"); assert.equal(e.details.amount, "zorunlu");
    return true;
  });
  assert.equal(calls[0].url, "https://api.paymentgateway.com.tr/v1/payments?status=captured&limit=5");
});

test("5xx yeniden denenir, aynı Idempotency-Key korunur", async () => {
  const { f, calls } = fake([{ status: 503, body: {} }, { throw: true }, { status: 201, body: { id: "cs_1", url: "u" } }]);
  const pgw = new PaymentGateway("k", { fetch: f });
  const s = await pgw.checkoutSessions.create({ amount: 5 });
  assert.equal(s.id, "cs_1");
  assert.equal(calls.length, 3);
  const keys = calls.map((c) => c.init.headers["Idempotency-Key"]);
  assert.ok(keys[0] && keys.every((k) => k === keys[0]));
});

test("webhook imzası", () => {
  const body = JSON.stringify({ id: "evt_1", type: "payment.captured", data: { id: "pay_1" } });
  const t = 1700000000;
  const sig = createHmac("sha256", "whsec").update(`${t}.${body}`).digest("hex");
  const ev = constructEvent(body, `t=${t},v1=${sig}`, "whsec", 300, t + 10);
  assert.equal(ev.data.id, "pay_1");
  assert.throws(() => constructEvent(body, `t=${t},v1=${sig}`, "yanlis", 300, t), WebhookSignatureError);
  assert.throws(() => constructEvent(body, `t=${t},v1=${sig}`, "whsec", 300, t + 301), /zaman aşımı/);
  assert.throws(() => constructEvent(body + " ", `t=${t},v1=${sig}`, "whsec", 300, t), WebhookSignatureError);
});
