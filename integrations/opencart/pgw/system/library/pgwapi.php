<?php
namespace Opencart\System\Library\Extension\Pgw;

/**
 * PaymentGateway.com.tr API yardımcısı (eklenti içi, bağımlılıksız). Kart verisi bu sınıftan hiç geçmez:
 * yalnızca barındırılan ödeme sayfası oturumu açılır, ödeme durumu sorgulanır ve webhook imzası doğrulanır.
 */
class PgwApi
{
    const BASE_URL = 'https://api.paymentgateway.com.tr';
    const VERSION = '1.0.0';

    /** @var string */
    private $apiKey;
    /** @var string */
    private $agent;

    public function __construct($apiKey, $agent)
    {
        $this->apiKey = (string) $apiKey;
        $this->agent = (string) $agent;
    }

    /**
     * @return array{0: array|null, 1: string|null} [yanıt, hata mesajı]
     */
    public function request($method, $path, $body = null, $idempotencyKey = null)
    {
        if ($this->apiKey === '') {
            return array(null, 'API anahtarı girilmemiş');
        }
        $headers = array(
            'Authorization: Bearer ' . $this->apiKey,
            'Accept: application/json',
            'User-Agent: ' . $this->agent . '/' . self::VERSION,
        );
        if ($idempotencyKey) {
            $headers[] = 'Idempotency-Key: ' . $idempotencyKey;
        }
        $ch = curl_init(self::BASE_URL . $path);
        $opts = array(
            CURLOPT_CUSTOMREQUEST => $method,
            CURLOPT_RETURNTRANSFER => true,
            CURLOPT_TIMEOUT => 30,
            CURLOPT_CONNECTTIMEOUT => 10,
            CURLOPT_SSL_VERIFYPEER => true,
            CURLOPT_SSL_VERIFYHOST => 2,
        );
        if ($body !== null) {
            $headers[] = 'Content-Type: application/json';
            $opts[CURLOPT_POSTFIELDS] = json_encode($body, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES);
        }
        $opts[CURLOPT_HTTPHEADER] = $headers;
        curl_setopt_array($ch, $opts);
        $raw = curl_exec($ch);
        if ($raw === false) {
            $err = curl_error($ch);
            curl_close($ch);
            return array(null, 'PaymentGateway API\'ye ulaşılamadı: ' . $err);
        }
        $code = (int) curl_getinfo($ch, CURLINFO_RESPONSE_CODE);
        curl_close($ch);
        $data = json_decode($raw, true);
        if ($code < 200 || $code >= 300) {
            $msg = 'HTTP ' . $code;
            if (is_array($data) && isset($data['error']['message'])) {
                $msg = $data['error']['message'];
                if (!empty($data['error']['details']) && is_array($data['error']['details'])) {
                    $msg .= ' (' . implode(', ', $data['error']['details']) . ')';
                }
            }
            return array(null, $msg);
        }
        return array(is_array($data) ? $data : array(), null);
    }

    /** Barındırılan ödeme sayfası oturumu açar. */
    public function createSession(array $params, $idempotencyKey)
    {
        return $this->request('POST', '/v1/checkout/sessions', $params, $idempotencyKey);
    }

    /**
     * Oturumun bağlı olduğu ödemeyi sunucudan sunucuya doğrular (tarayıcı dönüşüne güvenmeden).
     * @return array|null ödeme; henüz ödeme yoksa null
     */
    public function sessionPayment($sessionId)
    {
        list($s) = $this->request('GET', '/v1/checkout/sessions/' . rawurlencode($sessionId));
        if (!$s || empty($s['paymentId'])) {
            return null;
        }
        list($p) = $this->request('GET', '/v1/payments/' . rawurlencode($s['paymentId']));
        return $p;
    }

    /** Tutarı kuruşa çevirir. */
    public static function toMinor($amount, $currency)
    {
        $zero = array('JPY', 'KRW', 'CLP', 'VND', 'ISK', 'HUF');
        $d = in_array(strtoupper($currency), $zero, true) ? 0 : 2;
        return (int) round(((float) $amount) * pow(10, $d));
    }

    /**
     * X-Pgw-Signature (t=<unix>,v1=<hex>) doğrular; HMAC-SHA256(sır, "<t>.<ham gövde>"), ±300 sn.
     * @return array|null doğrulanmış olay
     */
    public static function verifyWebhook($body, $header, $secret)
    {
        if (!$secret || !$header) {
            return null;
        }
        $t = '';
        $sigs = array();
        foreach (explode(',', $header) as $part) {
            $kv = explode('=', trim($part), 2);
            if (count($kv) !== 2) {
                continue;
            }
            if ($kv[0] === 't') {
                $t = $kv[1];
            } elseif ($kv[0] === 'v1') {
                $sigs[] = $kv[1];
            }
        }
        if ($t === '' || !ctype_digit($t) || !$sigs || abs(time() - (int) $t) > 300) {
            return null;
        }
        $want = hash_hmac('sha256', $t . '.' . $body, $secret);
        foreach ($sigs as $s) {
            if (hash_equals($want, $s)) {
                $ev = json_decode($body, true);
                return is_array($ev) ? $ev : null;
            }
        }
        return null;
    }

    /** Ödeme tahsil edildi mi (tutar ve para birimi beklenenle aynıysa)? */
    public static function isPaid(array $p, $amountMinor, $currency)
    {
        return isset($p['status']) && in_array($p['status'], array('captured', 'authorized'), true)
            && (int) $p['amount'] === (int) $amountMinor && strtoupper((string) $p['currency']) === strtoupper($currency);
    }

    /** Ödeme kesin olarak başarısız mı? */
    public static function isFailed(array $p)
    {
        return isset($p['status']) && in_array($p['status'], array('declined', 'failed', 'cancelled'), true);
    }
}
