"""PaymentGateway Python istemcisi.

    from paymentgateway import PaymentGateway
    pgw = PaymentGateway(os.environ["PGW_API_KEY"])
    session = pgw.checkout_sessions.create(amount=125000, currency="TRY", returnUrl="https://...")

Tutarlar kuruş (en küçük birim) cinsindendir. Bağımlılığı yoktur (yalnızca standart kütüphane).
"""
from .client import (
    DEFAULT_BASE_URL,
    VERSION,
    ConnectionError,
    PaymentGateway,
    PaymentGatewayError,
)
from .webhook import SignatureVerificationError, construct_event

__all__ = [
    "PaymentGateway",
    "PaymentGatewayError",
    "ConnectionError",
    "SignatureVerificationError",
    "construct_event",
    "VERSION",
    "DEFAULT_BASE_URL",
]
__version__ = VERSION
