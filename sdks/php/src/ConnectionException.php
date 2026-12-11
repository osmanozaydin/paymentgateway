<?php

namespace PaymentGateway;

/** Ağ hatası / zaman aşımı. İstek sunucuya ulaşmış olabilir: aynı Idempotency-Key ile tekrar deneyin. */
class ConnectionException extends \RuntimeException
{
}
