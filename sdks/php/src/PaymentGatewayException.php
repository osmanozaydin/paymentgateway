<?php

namespace PaymentGateway;

/** API'nin döndüğü hata. getErrorCode() makine tarafından okunabilir koddur; getDetails() alan bazlı doğrulama hatalarıdır. */
class PaymentGatewayException extends \RuntimeException
{
    /** @var int */
    private $status;
    /** @var string */
    private $errorCode;
    /** @var array<string,string> */
    private $details;

    public function __construct(int $status, string $errorCode, string $message, array $details = [])
    {
        parent::__construct($message, $status);
        $this->status = $status;
        $this->errorCode = $errorCode;
        $this->details = $details;
    }

    public function getStatus(): int { return $this->status; }
    public function getErrorCode(): string { return $this->errorCode; }
    /** @return array<string,string> */
    public function getDetails(): array { return $this->details; }
}
