import hashlib
import hmac
import json
import unittest

from paymentgateway import ConnectionError, PaymentGateway, PaymentGatewayError, SignatureVerificationError, construct_event


class Fake:
    def __init__(self, responses):
        self.responses = list(responses)
        self.calls = []

    def __call__(self, method, url, headers, body, timeout):
        self.calls.append((method, url, dict(headers), body))
        r = self.responses.pop(0) if self.responses else (200, b"{}")
        if r == "net":
            raise ConnectionError("net")
        return r


class ClientTest(unittest.TestCase):
    def setUp(self):
        PaymentGateway._sleep = staticmethod(lambda a: None)

    def test_create(self):
        f = Fake([(201, b'{"id":"pay_1","status":"requires_action"}')])
        pgw = PaymentGateway("pgw_test_x", base_url="https://api.example/", transport=f)
        p = pgw.payments.create(amount=1000, description="Sipariş", idempotency_key="k1")
        self.assertEqual(p["id"], "pay_1")
        m, url, h, body = f.calls[0]
        self.assertEqual((m, url), ("POST", "https://api.example/v1/payments"))
        self.assertEqual(h["Authorization"], "Bearer pgw_test_x")
        self.assertEqual(h["Idempotency-Key"], "k1")
        self.assertEqual(json.loads(body)["description"], "Sipariş")

    def test_error(self):
        f = Fake([(422, '{"error":{"code":"validation_failed","message":"Geçersiz","details":{"amount":"zorunlu"}}}'.encode())])
        pgw = PaymentGateway("k", transport=f, max_retries=0)
        with self.assertRaises(PaymentGatewayError) as cm:
            pgw.payments.list(status="captured", limit=5)
        e = cm.exception
        self.assertEqual((e.status, e.code, e.details["amount"]), (422, "validation_failed", "zorunlu"))
        self.assertEqual(f.calls[0][1], "https://api.paymentgateway.com.tr/v1/payments?status=captured&limit=5")

    def test_retry_same_key(self):
        f = Fake([(503, b"{}"), "net", (201, b'{"id":"cs_1","url":"u"}')])
        s = PaymentGateway("k", transport=f).checkout_sessions.create(amount=5)
        self.assertEqual(s["id"], "cs_1")
        keys = {c[2]["Idempotency-Key"] for c in f.calls}
        self.assertEqual((len(f.calls), len(keys)), (3, 1))

    def test_webhook(self):
        body = '{"id":"evt_1","type":"payment.captured","data":{"id":"pay_1"}}'
        t = 1700000000
        sig = hmac.new(b"whsec", ("%d.%s" % (t, body)).encode(), hashlib.sha256).hexdigest()
        self.assertEqual(construct_event(body, "t=%d,v1=%s" % (t, sig), "whsec", now=t + 10)["data"]["id"], "pay_1")
        for secret, now, b in (("yanlis", t, body), ("whsec", t + 301, body), ("whsec", t, body + " ")):
            with self.assertRaises(SignatureVerificationError):
                construct_event(b, "t=%d,v1=%s" % (t, sig), secret, now=now)


if __name__ == "__main__":
    unittest.main()
