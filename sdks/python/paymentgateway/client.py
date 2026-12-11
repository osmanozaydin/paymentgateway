import json
import random
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from typing import Any, Callable, Dict, Optional, Tuple

VERSION = "0.1.0"
DEFAULT_BASE_URL = "https://api.paymentgateway.com.tr"

Transport = Callable[[str, str, Dict[str, str], Optional[bytes], float], Tuple[int, bytes]]


class PaymentGatewayError(Exception):
    """API'nin döndüğü hata. ``code`` makine tarafından okunabilir; ``details`` alan bazlı doğrulama hatalarıdır."""

    def __init__(self, status: int, code: str, message: str, details: Optional[Dict[str, str]] = None):
        super().__init__(message)
        self.status = status
        self.code = code
        self.message = message
        self.details = details or {}


class ConnectionError(Exception):  # noqa: A001 - paket içi ad
    """Ağ hatası / zaman aşımı. İstek sunucuya ulaşmış olabilir: aynı Idempotency-Key ile tekrar deneyin."""


def _urllib_transport(method: str, url: str, headers: Dict[str, str], body: Optional[bytes], timeout: float) -> Tuple[int, bytes]:
    req = urllib.request.Request(url, data=body, method=method, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as res:
            return res.status, res.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()
    except (urllib.error.URLError, TimeoutError, OSError) as e:
        raise ConnectionError("PaymentGateway API'ye ulaşılamadı: %s" % e) from e


class PaymentGateway:
    def __init__(self, api_key: str, base_url: str = DEFAULT_BASE_URL, timeout: float = 60.0, max_retries: int = 2,
                 transport: Optional[Transport] = None):
        if not api_key:
            raise ValueError("PaymentGateway: API anahtarı gerekli")
        self._api_key = api_key
        self._base_url = base_url.rstrip("/")
        self._timeout = timeout
        self._max_retries = max_retries
        self._transport = transport or _urllib_transport
        self.payments = Payments(self)
        self.checkout_sessions = CheckoutSessions(self)
        self.cards = Cards(self)
        self.recurring = Recurring(self)
        self.bins = Bins(self)

    def request(self, method: str, path: str, body: Optional[Dict[str, Any]] = None,
                query: Optional[Dict[str, Any]] = None, idempotency_key: Optional[str] = None) -> Dict[str, Any]:
        """Düşük seviyeli istek; kaynak sınıflarında olmayan uçlar için kullanılabilir."""
        url = self._base_url + path
        if query:
            q = {k: v for k, v in query.items() if v is not None and v != ""}
            if q:
                url += "?" + urllib.parse.urlencode(q)
        headers = {
            "Authorization": "Bearer " + self._api_key,
            "Accept": "application/json",
            "User-Agent": "pgw-python/" + VERSION,
        }
        data = None
        if body is not None:
            data = json.dumps(body, ensure_ascii=False).encode("utf-8")
            headers["Content-Type"] = "application/json"
        if idempotency_key is None and method == "POST":
            idempotency_key = str(uuid.uuid4())  # güvenli yeniden deneme için her POST'a anahtar
        if idempotency_key:
            headers["Idempotency-Key"] = idempotency_key

        attempt = 0
        while True:
            try:
                status, raw = self._transport(method, url, headers, data, self._timeout)
            except ConnectionError:
                if attempt < self._max_retries:
                    self._sleep(attempt)
                    attempt += 1
                    continue
                raise
            if (status >= 500 or status == 429) and attempt < self._max_retries:
                self._sleep(attempt)
                attempt += 1
                continue
            text = raw.decode("utf-8", "replace") if raw else ""
            try:
                parsed = json.loads(text) if text else {}
            except ValueError:
                parsed = None
            if status < 200 or status >= 300:
                err = parsed.get("error") if isinstance(parsed, dict) and isinstance(parsed.get("error"), dict) else {}
                raise PaymentGatewayError(status, err.get("code") or "http_%d" % status,
                                          err.get("message") or text or "HTTP %d" % status, err.get("details"))
            return parsed if isinstance(parsed, dict) else {}

    @staticmethod
    def _sleep(attempt: int) -> None:
        time.sleep(min(2.0, 0.3 * (2 ** attempt)) + random.random() / 10)


def _id(v: str) -> str:
    return urllib.parse.quote(v, safe="")


class _Resource:
    def __init__(self, client: PaymentGateway):
        self._c = client


class Payments(_Resource):
    def create(self, idempotency_key: Optional[str] = None, **params: Any) -> Dict[str, Any]:
        """3D'de status "requires_action" ve nextAction döner; müşteriyi oraya yönlendirin."""
        return self._c.request("POST", "/v1/payments", params, idempotency_key=idempotency_key)

    def retrieve(self, payment_id: str) -> Dict[str, Any]:
        return self._c.request("GET", "/v1/payments/" + _id(payment_id))

    def list(self, **query: Any) -> Dict[str, Any]:
        return self._c.request("GET", "/v1/payments", query=query)

    def capture(self, payment_id: str, amount: Optional[int] = None, idempotency_key: Optional[str] = None) -> Dict[str, Any]:
        return self._c.request("POST", "/v1/payments/%s/capture" % _id(payment_id), {} if amount is None else {"amount": amount}, idempotency_key=idempotency_key)

    def cancel(self, payment_id: str, idempotency_key: Optional[str] = None) -> Dict[str, Any]:
        return self._c.request("POST", "/v1/payments/%s/cancel" % _id(payment_id), {}, idempotency_key=idempotency_key)

    def refund(self, payment_id: str, amount: Optional[int] = None, idempotency_key: Optional[str] = None) -> Dict[str, Any]:
        return self._c.request("POST", "/v1/payments/%s/refund" % _id(payment_id), {} if amount is None else {"amount": amount}, idempotency_key=idempotency_key)

    def query(self, payment_id: str) -> Dict[str, Any]:
        """Bankadan güncel durumu sorgular."""
        return self._c.request("POST", "/v1/payments/%s/query" % _id(payment_id), {})


class CheckoutSessions(_Resource):
    def create(self, idempotency_key: Optional[str] = None, **params: Any) -> Dict[str, Any]:
        """Barındırılan ödeme sayfası oluşturur; müşteriyi session["url"] adresine yönlendirin."""
        return self._c.request("POST", "/v1/checkout/sessions", params, idempotency_key=idempotency_key)

    def retrieve(self, session_id: str) -> Dict[str, Any]:
        return self._c.request("GET", "/v1/checkout/sessions/" + _id(session_id))


class Cards(_Resource):
    def create(self, idempotency_key: Optional[str] = None, **params: Any) -> Dict[str, Any]:
        return self._c.request("POST", "/v1/cards", params, idempotency_key=idempotency_key)

    def list(self, **query: Any) -> Dict[str, Any]:
        return self._c.request("GET", "/v1/cards", query=query)

    def retrieve(self, card_id: str) -> Dict[str, Any]:
        return self._c.request("GET", "/v1/cards/" + _id(card_id))

    def delete(self, card_id: str) -> Dict[str, Any]:
        return self._c.request("DELETE", "/v1/cards/" + _id(card_id))


class Recurring(_Resource):
    def create(self, idempotency_key: Optional[str] = None, **params: Any) -> Dict[str, Any]:
        return self._c.request("POST", "/v1/recurring", params, idempotency_key=idempotency_key)

    def list(self, **query: Any) -> Dict[str, Any]:
        return self._c.request("GET", "/v1/recurring", query=query)

    def retrieve(self, plan_id: str) -> Dict[str, Any]:
        return self._c.request("GET", "/v1/recurring/" + _id(plan_id))

    def update(self, plan_id: str, **params: Any) -> Dict[str, Any]:
        return self._c.request("PATCH", "/v1/recurring/" + _id(plan_id), params)

    def pause(self, plan_id: str) -> Dict[str, Any]:
        return self._c.request("POST", "/v1/recurring/%s/pause" % _id(plan_id), {})

    def resume(self, plan_id: str) -> Dict[str, Any]:
        return self._c.request("POST", "/v1/recurring/%s/resume" % _id(plan_id), {})

    def cancel(self, plan_id: str) -> Dict[str, Any]:
        return self._c.request("POST", "/v1/recurring/%s/cancel" % _id(plan_id), {})


class Bins(_Resource):
    def retrieve(self, bin_: str) -> Dict[str, Any]:
        return self._c.request("GET", "/v1/bins/" + _id(bin_))
