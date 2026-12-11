<?php

namespace PaymentGateway;

final class Webhook
{
    /**
     * X-Pgw-Signature başlığını (t=<unix>,v1=<hex>) doğrular ve olayı dizi olarak döner.
     * Gövdeyi ham haliyle verin: file_get_contents('php://input').
     *
     * @return array<string,mixed>
     * @throws SignatureVerificationException
     */
    public static function constructEvent(string $payload, ?string $signatureHeader, string $secret, int $tolerance = 300, ?int $now = null): array
    {
        if (!$signatureHeader) {
            throw new SignatureVerificationException('imza başlığı yok');
        }
        $t = '';
        $sigs = [];
        foreach (explode(',', $signatureHeader) as $part) {
            $kv = explode('=', trim($part), 2);
            if (count($kv) !== 2) {
                continue;
            }
            if ($kv[0] === 't') {
                $t = $kv[1];
            } elseif ($kv[0] === 'v1' && $kv[1] !== '') {
                $sigs[] = $kv[1];
            }
        }
        if ($t === '' || !ctype_digit($t) || !$sigs) {
            throw new SignatureVerificationException('imza başlığı hatalı');
        }
        $now = $now ?? time();
        if (abs($now - (int) $t) > $tolerance) {
            throw new SignatureVerificationException('imza zaman aşımına uğramış');
        }
        $want = hash_hmac('sha256', $t . '.' . $payload, $secret);
        $ok = false;
        foreach ($sigs as $s) {
            if (hash_equals($want, $s)) {
                $ok = true;
            }
        }
        if (!$ok) {
            throw new SignatureVerificationException('imza doğrulanamadı');
        }
        $event = json_decode($payload, true);
        if (!is_array($event)) {
            throw new SignatureVerificationException('gövde JSON değil');
        }
        return $event;
    }
}
