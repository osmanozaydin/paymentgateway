import hashlib
import hmac
import json
import time
from typing import Any, Dict, Optional, Union


class SignatureVerificationError(Exception):
    pass


def construct_event(payload: Union[str, bytes], signature_header: Optional[str], secret: str,
                    tolerance: int = 300, now: Optional[int] = None) -> Dict[str, Any]:
    """X-Pgw-Signature başlığını (t=<unix>,v1=<hex>) doğrular ve olayı döner.

    Gövdeyi ham haliyle verin (Flask: ``request.get_data()``, Django: ``request.body``)."""
    body = payload.decode("utf-8") if isinstance(payload, bytes) else payload
    if not signature_header:
        raise SignatureVerificationError("imza başlığı yok")
    t, sigs = "", []
    for part in signature_header.split(","):
        k, _, v = part.strip().partition("=")
        if k == "t":
            t = v
        elif k == "v1" and v:
            sigs.append(v)
    if not t.isdigit() or not sigs:
        raise SignatureVerificationError("imza başlığı hatalı")
    now = int(time.time()) if now is None else now
    if abs(now - int(t)) > tolerance:
        raise SignatureVerificationError("imza zaman aşımına uğramış")
    want = hmac.new(secret.encode("utf-8"), (t + "." + body).encode("utf-8"), hashlib.sha256).hexdigest()
    if not any(hmac.compare_digest(want, s) for s in sigs):
        raise SignatureVerificationError("imza doğrulanamadı")
    return json.loads(body)
