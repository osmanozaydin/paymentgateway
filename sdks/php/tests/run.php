<?php
// Bağımlılıksız test betiği: php tests/run.php
spl_autoload_register(function ($c) {
    $p = __DIR__ . '/../src/' . str_replace(['PaymentGateway\\', '\\'], ['', '/'], $c) . '.php';
    if (is_file($p)) {
        require $p;
    }
});

use PaymentGateway\Client;
use PaymentGateway\PaymentGatewayException;
use PaymentGateway\SignatureVerificationException;
use PaymentGateway\Webhook;

$fails = 0;
function check($cond, $name)
{
    global $fails;
    echo ($cond ? "ok   " : "FAIL ") . $name . "\n";
    if (!$cond) {
        $fails++;
    }
}

$calls = [];
$queue = [];
$transport = function ($m, $u, $h, $b) use (&$calls, &$queue) {
    $calls[] = compact('m', 'u', 'h', 'b');
    $r = array_shift($queue) ?: [200, '{}'];
    if ($r === 'net') {
        throw new \PaymentGateway\ConnectionException('net');
    }
    return $r;
};

$pgw = new Client('pgw_test_x', ['baseUrl' => 'https://api.example/', 'transport' => $transport]);
$queue = [[201, '{"id":"pay_1","status":"requires_action"}']];
$p = $pgw->payments->create(['amount' => 1000, 'description' => 'Sipariş'], ['idempotencyKey' => 'k1']);
check($p['id'] === 'pay_1', 'ödeme oluşturma yanıtı');
check($calls[0]['u'] === 'https://api.example/v1/payments' && $calls[0]['m'] === 'POST', 'yol ve yöntem');
check(in_array('Authorization: Bearer pgw_test_x', $calls[0]['h'], true), 'yetki başlığı');
check(in_array('Idempotency-Key: k1', $calls[0]['h'], true), 'idempotency başlığı');
check(json_decode($calls[0]['b'], true)['description'] === 'Sipariş', 'gövde UTF-8');

$calls = [];
$queue = [[422, '{"error":{"code":"validation_failed","message":"Geçersiz","details":{"amount":"zorunlu"}}}']];
try {
    (new Client('k', ['transport' => $transport, 'maxRetries' => 0]))->payments->all(['status' => 'captured', 'limit' => 5]);
    check(false, 'hata fırlatılmalı');
} catch (PaymentGatewayException $e) {
    check($e->getStatus() === 422 && $e->getErrorCode() === 'validation_failed' && $e->getDetails()['amount'] === 'zorunlu', 'hata nesnesi');
}
check($calls[0]['u'] === 'https://api.paymentgateway.com.tr/v1/payments?status=captured&limit=5', 'liste sorgusu');

$calls = [];
$queue = [[503, '{}'], 'net', [201, '{"id":"cs_1","url":"u"}']];
$s = $pgw->checkoutSessions->create(['amount' => 5]);
$keys = array_map(function ($c) {
    foreach ($c['h'] as $h) {
        if (strpos($h, 'Idempotency-Key: ') === 0) {
            return $h;
        }
    }
    return null;
}, $calls);
check($s['id'] === 'cs_1' && count($calls) === 3, '5xx ve ağ hatası yeniden denenir');
check($keys[0] !== null && count(array_unique($keys)) === 1, 'yeniden denemede aynı anahtar');

$body = '{"id":"evt_1","type":"payment.captured","data":{"id":"pay_1"}}';
$t = 1700000000;
$sig = hash_hmac('sha256', $t . '.' . $body, 'whsec');
$ev = Webhook::constructEvent($body, "t=$t,v1=$sig", 'whsec', 300, $t + 10);
check($ev['data']['id'] === 'pay_1', 'webhook doğrulama');
foreach ([['yanlis', $t, $body], ['whsec', $t + 301, $body], ['whsec', $t, $body . ' ']] as $i => $c) {
    try {
        Webhook::constructEvent($c[2], "t=$t,v1=$sig", $c[0], 300, $c[1]);
        check(false, "webhook red $i");
    } catch (SignatureVerificationException $e) {
        check(true, "webhook red $i");
    }
}
exit($fails ? 1 : 0);
