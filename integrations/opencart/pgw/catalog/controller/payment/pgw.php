<?php
namespace Opencart\Catalog\Controller\Extension\Pgw\Payment;

require_once DIR_EXTENSION . 'pgw/system/library/pgwapi.php';

use Opencart\System\Library\Extension\Pgw\PgwApi;

/**
 * PaymentGateway.com.tr — barındırılan ödeme sayfası. Kart bilgisi mağazaya hiç uğramaz: müşteri ödeme sayfasına
 * yönlendirilir; sonuç imzalı webhook ile (ve dönüşte sunucudan sunucuya sorgu ile) siparişe işlenir.
 */
class Pgw extends \Opencart\System\Engine\Controller
{
    private function sep(): string
    {
        return version_compare(VERSION, '4.0.2.0', '>=') ? '.' : '|';
    }

    private function api(): PgwApi
    {
        $mode = $this->config->get('payment_pgw_mode') === 'live' ? 'live' : 'test';
        return new PgwApi((string) $this->config->get('payment_pgw_' . $mode . '_api_key'), 'pgw-opencart');
    }

    /** Ödeme adımındaki "Siparişi onayla" düğmesi. */
    public function index(): string
    {
        $this->load->language('extension/pgw/payment/pgw');
        $data['confirm'] = $this->url->link('extension/pgw/payment/pgw' . $this->sep() . 'confirm', 'language=' . $this->config->get('config_language'));
        return $this->load->view('extension/pgw/payment/pgw', $data);
    }

    /** Siparişi "beklemede" olarak kaydeder, ödeme oturumu açar ve müşteriyi ödeme sayfasına yönlendirir. */
    public function confirm(): void
    {
        $this->load->language('extension/pgw/payment/pgw');
        $json = [];
        $orderId = (int) ($this->session->data['order_id'] ?? 0);
        $method = $this->session->data['payment_method'] ?? '';
        $code = is_array($method) ? ($method['code'] ?? '') : (string) $method;
        if (!$orderId) {
            $json['error'] = $this->language->get('error_order');
        } elseif ($code !== 'pgw' && $code !== 'pgw.pgw') {
            $json['error'] = $this->language->get('error_payment_method');
        }
        if (!$json) {
            $this->load->model('checkout/order');
            $this->load->model('extension/pgw/payment/pgw');
            $order = $this->model_checkout_order->getOrder($orderId);
            $currency = (string) $order['currency_code'];
            $total = $this->currency->format((float) $order['total'], $currency, (float) $order['currency_value'], false);
            $amount = PgwApi::toMinor($total, $currency);
            $back = $this->url->link('extension/pgw/payment/pgw' . $this->sep() . 'back', 'language=' . $this->config->get('config_language') . '&order_id=' . $orderId, true);
            list($s, $err) = $this->api()->createSession([
                'amount' => $amount,
                'currency' => $currency,
                'merchantOrderId' => (string) $orderId,
                'description' => sprintf($this->language->get('text_description'), $orderId),
                'customer' => [
                    'name' => trim($order['firstname'] . ' ' . $order['lastname']),
                    'email' => $order['email'],
                    'phone' => $order['telephone'],
                ],
                'returnUrl' => str_replace('&amp;', '&', $back),
                'metadata' => ['platform' => 'opencart', 'opencart_order_id' => $orderId, 'store' => $this->config->get('config_url')],
                'expiresInMinutes' => 120,
            ], 'oc-' . $orderId . '-' . $amount . '-' . $currency);
            if ($err || empty($s['url'])) {
                $json['error'] = sprintf($this->language->get('error_session'), $err ?: '-');
            } else {
                $this->model_extension_pgw_payment_pgw->saveSession($orderId, (string) $s['id'], $amount, $currency);
                $pending = (int) $this->config->get('config_order_status_id');
                $this->model_checkout_order->addHistory($orderId, $pending, sprintf($this->language->get('text_redirected'), $s['id']));
                $json['redirect'] = $s['url'];
            }
        }
        $this->response->addHeader('Content-Type: application/json');
        $this->response->setOutput(json_encode($json));
    }

    /** Müşteri ödeme sayfasından döner: sonuç sunucudan sunucuya doğrulanır, tarayıcı parametrelerine güvenilmez. */
    public function back(): void
    {
        $orderId = (int) ($this->request->get['order_id'] ?? 0);
        $paid = $orderId && $this->settle($orderId, null);
        $lang = 'language=' . $this->config->get('config_language');
        if ($paid) {
            $this->response->redirect($this->url->link('checkout/success', $lang, true));
            return;
        }
        $this->load->language('extension/pgw/payment/pgw');
        $this->session->data['error'] = $this->language->get('error_not_paid');
        $this->response->redirect($this->url->link('checkout/checkout', $lang, true));
    }

    /** Webhook: imzalı ödeme bildirimi. */
    public function callback(): void
    {
        $body = (string) file_get_contents('php://input');
        $sig = (string) ($this->request->server['HTTP_X_PGW_SIGNATURE'] ?? '');
        $event = PgwApi::verifyWebhook($body, $sig, (string) $this->config->get('payment_pgw_webhook_secret'));
        if (!$event) {
            http_response_code(401);
            $this->response->setOutput('invalid signature');
            return;
        }
        $data = $event['data'] ?? [];
        if (strpos((string) ($event['type'] ?? ''), 'payment.') === 0 && !empty($data['merchantOrderId']) && ctype_digit((string) $data['merchantOrderId'])) {
            $this->settle((int) $data['merchantOrderId'], $data);
        }
        $this->response->setOutput('OK');
    }

    /**
     * Siparişi ödeme durumuna göre günceller (idempotent). $payment verilmezse API'den sorgulanır.
     * @return bool sipariş ödenmiş mi
     */
    private function settle(int $orderId, ?array $payment): bool
    {
        $this->load->model('checkout/order');
        $this->load->model('extension/pgw/payment/pgw');
        $order = $this->model_checkout_order->getOrder($orderId);
        $rec = $this->model_extension_pgw_payment_pgw->getSession($orderId);
        if (!$order || !$rec) {
            return false;
        }
        if ($payment === null) {
            $payment = $this->api()->sessionPayment($rec['session_id']);
            if (!$payment) {
                return false;
            }
        }
        $paidStatus = (int) $this->config->get('payment_pgw_order_status_id');
        $failedStatus = (int) $this->config->get('payment_pgw_failed_status_id');
        $current = (int) $order['order_status_id'];
        if (PgwApi::isPaid($payment, (int) $rec['amount'], (string) $rec['currency'])) {
            if ($current !== $paidStatus) {
                $this->model_checkout_order->addHistory($orderId, $paidStatus, 'PaymentGateway: ödeme alındı (' . ($payment['id'] ?? '') . ')', true);
            }
            return true;
        }
        if (PgwApi::isFailed($payment) && $current !== $paidStatus && $failedStatus && $current !== $failedStatus) {
            $msg = $payment['error']['message'] ?? $payment['status'];
            $this->model_checkout_order->addHistory($orderId, $failedStatus, 'PaymentGateway: ödeme başarısız (' . $msg . ')');
        }
        return $current === $paidStatus;
    }
}
