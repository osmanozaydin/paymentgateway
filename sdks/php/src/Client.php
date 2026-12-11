<?php

namespace PaymentGateway;

/**
 * PaymentGateway PHP istemcisi.
 *
 *   $pgw = new \PaymentGateway\Client(getenv('PGW_API_KEY'));
 *   $session = $pgw->checkoutSessions->create(['amount' => 125000, 'currency' => 'TRY', 'returnUrl' => 'https://...']);
 *   header('Location: ' . $session['url']);
 *
 * Tutarlar kuruş (en küçük birim) cinsindendir. Yanıtlar ilişkisel dizi olarak döner.
 */
class Client
{
    const VERSION = '0.1.0';
    const DEFAULT_BASE_URL = 'https://api.paymentgateway.com.tr';

    /** @var Resources\Payments */
    public $payments;
    /** @var Resources\CheckoutSessions */
    public $checkoutSessions;
    /** @var Resources\Cards */
    public $cards;
    /** @var Resources\Recurring */
    public $recurring;
    /** @var Resources\Bins */
    public $bins;

    /** @var string */
    private $apiKey;
    /** @var string */
    private $baseUrl;
    /** @var int */
    private $timeout;
    /** @var int */
    private $maxRetries;
    /** @var callable|null fn(string $method, string $url, array $headers, ?string $body): array{0:int,1:string} */
    private $transport;

    /**
     * @param array{baseUrl?:string,timeout?:int,maxRetries?:int,transport?:callable} $options
     */
    public function __construct(string $apiKey, array $options = [])
    {
        if ($apiKey === '') {
            throw new \InvalidArgumentException('PaymentGateway: API anahtarı gerekli');
        }
        $this->apiKey = $apiKey;
        $this->baseUrl = rtrim($options['baseUrl'] ?? self::DEFAULT_BASE_URL, '/');
        $this->timeout = (int) ($options['timeout'] ?? 60);
        $this->maxRetries = (int) ($options['maxRetries'] ?? 2);
        $this->transport = $options['transport'] ?? null;
        $this->payments = new Resources\Payments($this);
        $this->checkoutSessions = new Resources\CheckoutSessions($this);
        $this->cards = new Resources\Cards($this);
        $this->recurring = new Resources\Recurring($this);
        $this->bins = new Resources\Bins($this);
    }

    /**
     * Düşük seviyeli istek.
     *
     * @param array<string,mixed>|null $body
     * @param array<string,mixed> $query
     * @param array{idempotencyKey?:string} $opts
     * @return array<string,mixed>
     */
    public function request(string $method, string $path, ?array $body = null, array $query = [], array $opts = []): array
    {
        $url = $this->baseUrl . $path;
        $query = array_filter($query, function ($v) { return $v !== null && $v !== ''; });
        if ($query) {
            $url .= '?' . http_build_query($query, '', '&', PHP_QUERY_RFC3986);
        }
        $headers = [
            'Authorization: Bearer ' . $this->apiKey,
            'Accept: application/json',
            'User-Agent: pgw-php/' . self::VERSION,
        ];
        $payload = null;
        if ($body !== null) {
            $payload = json_encode((object) $body, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES);
            $headers[] = 'Content-Type: application/json';
        }
        $idem = $opts['idempotencyKey'] ?? ($method === 'POST' ? self::uuid() : null);
        if ($idem) {
            $headers[] = 'Idempotency-Key: ' . $idem;
        }

        for ($attempt = 0;; $attempt++) {
            try {
                list($status, $raw) = $this->send($method, $url, $headers, $payload);
            } catch (ConnectionException $e) {
                if ($attempt < $this->maxRetries) {
                    usleep(self::backoff($attempt));
                    continue;
                }
                throw $e;
            }
            if (($status >= 500 || $status === 429) && $attempt < $this->maxRetries) {
                usleep(self::backoff($attempt));
                continue;
            }
            $data = $raw === '' ? [] : json_decode($raw, true);
            if ($status < 200 || $status >= 300) {
                $err = is_array($data) && isset($data['error']) && is_array($data['error']) ? $data['error'] : [];
                throw new PaymentGatewayException(
                    $status,
                    (string) ($err['code'] ?? 'http_' . $status),
                    (string) ($err['message'] ?? ($raw !== '' ? $raw : 'HTTP ' . $status)),
                    isset($err['details']) && is_array($err['details']) ? $err['details'] : []
                );
            }
            return is_array($data) ? $data : [];
        }
    }

    /** @return array{0:int,1:string} */
    private function send(string $method, string $url, array $headers, ?string $body): array
    {
        if ($this->transport) {
            return call_user_func($this->transport, $method, $url, $headers, $body);
        }
        $ch = curl_init($url);
        curl_setopt_array($ch, [
            CURLOPT_CUSTOMREQUEST => $method,
            CURLOPT_HTTPHEADER => $headers,
            CURLOPT_RETURNTRANSFER => true,
            CURLOPT_TIMEOUT => $this->timeout,
            CURLOPT_CONNECTTIMEOUT => 10,
            CURLOPT_SSL_VERIFYPEER => true,
            CURLOPT_SSL_VERIFYHOST => 2,
            CURLOPT_PROTOCOLS => CURLPROTO_HTTPS | CURLPROTO_HTTP,
        ]);
        if ($body !== null) {
            curl_setopt($ch, CURLOPT_POSTFIELDS, $body);
        }
        $raw = curl_exec($ch);
        if ($raw === false) {
            $msg = curl_error($ch);
            curl_close($ch);
            throw new ConnectionException('PaymentGateway API\'ye ulaşılamadı: ' . $msg);
        }
        $status = (int) curl_getinfo($ch, CURLINFO_RESPONSE_CODE);
        curl_close($ch);
        return [$status, (string) $raw];
    }

    private static function backoff(int $attempt): int
    {
        return (min(2000, 300 * (2 ** $attempt)) + random_int(0, 100)) * 1000;
    }

    private static function uuid(): string
    {
        $b = random_bytes(16);
        $b[6] = chr((ord($b[6]) & 0x0f) | 0x40);
        $b[8] = chr((ord($b[8]) & 0x3f) | 0x80);
        return vsprintf('%s%s-%s-%s-%s-%s%s%s', str_split(bin2hex($b), 4));
    }
}
