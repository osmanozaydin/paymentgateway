<?php
/**
 * Plugin Name: PaymentGateway.com.tr için WooCommerce
 * Plugin URI: https://paymentgateway.com.tr/docs/eklentiler
 * Description: WooCommerce mağazanızda PaymentGateway.com.tr barındırılan ödeme sayfası ile tahsilat alın. Kart bilgisi mağaza sunucunuza hiç uğramaz.
 * Version: 1.1.0
 * Author: PaymentGateway.com.tr
 * Author URI: https://paymentgateway.com.tr
 * Text Domain: payment-gateway-tr
 * Requires Plugins: woocommerce
 * WC requires at least: 8.0
 * WC tested up to: 9.0
 *
 * Kart verisi bu eklentiden hiç geçmez: müşteri PaymentGateway'in barındırılan ödeme sayfasına yönlendirilir,
 * ödeme orada tamamlanır ve sonuç imzalı bir webhook ile bu eklentiye bildirilir. Bkz. https://paymentgateway.com.tr/docs/cards
 */

if (!defined('ABSPATH')) {
    exit;
}

add_action('plugins_loaded', 'pgw_woocommerce_init', 11);

function pgw_woocommerce_init()
{
    if (!class_exists('WC_Payment_Gateway')) {
        return; // WooCommerce etkin değil
    }

    /**
     * WC_Gateway_PGW: barındırılan ödeme sayfasına yönlendirir; sonucu imzalı webhook ile alır.
     */
    class WC_Gateway_PGW extends WC_Payment_Gateway
    {
        /** @var string test | live */
        public $pgw_mode;
        public $pgw_api_key;
        public $pgw_webhook_secret;
        public $pgw_api_base;

        public function __construct()
        {
            $this->id = 'pgw';
            $this->icon = '';
            $this->has_fields = false;
            $this->method_title = 'PaymentGateway.com.tr';
            $this->method_description = 'Barındırılan ödeme sayfasıyla kart tahsilatı. Kart bilgisi mağazanıza uğramaz; ödeme sonucu imzalı webhook ile bildirilir.';
            $this->supports = array('products');

            $this->init_form_fields();
            $this->init_settings();

            $this->title = $this->get_option('title', 'Kredi/Banka Kartı');
            $this->description = $this->get_option('description', 'Güvenli ödeme sayfasına yönlendirileceksiniz.');
            $this->enabled = $this->get_option('enabled', 'no');
            $this->pgw_mode = $this->get_option('mode', 'test');
            $this->pgw_api_key = $this->pgw_mode === 'live' ? $this->get_option('live_api_key') : $this->get_option('test_api_key');
            $this->pgw_webhook_secret = $this->get_option('webhook_secret');
            $this->pgw_api_base = 'https://api.paymentgateway.com.tr';

            add_action('woocommerce_update_options_payment_gateways_' . $this->id, array($this, 'process_admin_options'));
            add_action('woocommerce_api_' . strtolower(get_class($this)), array($this, 'handle_webhook'));
            add_action('woocommerce_thankyou_' . $this->id, array($this, 'thankyou_page'));
        }

        public function init_form_fields()
        {
            $this->form_fields = array(
                'enabled' => array('title' => 'Etkinleştir', 'type' => 'checkbox', 'label' => 'PaymentGateway ile ödemeyi etkinleştir', 'default' => 'no'),
                'title' => array('title' => 'Başlık', 'type' => 'text', 'description' => 'Ödeme adımında müşteriye gösterilir.', 'default' => 'Kredi/Banka Kartı', 'desc_tip' => true),
                'description' => array('title' => 'Açıklama', 'type' => 'textarea', 'default' => 'Kart bilgilerinizi güvenli ödeme sayfasında gireceksiniz.'),
                'mode' => array('title' => 'Mod', 'type' => 'select', 'options' => array('test' => 'Test', 'live' => 'Canlı'), 'default' => 'test',
                    'description' => 'Test modunda gerçek tahsilat yapılmaz.'),
                'test_api_key' => array('title' => 'Test API Anahtarı', 'type' => 'password', 'description' => 'Panel → Geliştirici → API Anahtarları (Test).', 'desc_tip' => true),
                'live_api_key' => array('title' => 'Canlı API Anahtarı', 'type' => 'password', 'description' => 'Panel → Geliştirici → API Anahtarları (Canlı).', 'desc_tip' => true),
                'webhook_secret' => array('title' => 'Webhook İmza Sırrı', 'type' => 'password',
                    'description' => 'Panel → Geliştirici → Webhook\'lar\'da bu adres için oluşturduğunuz uç noktanın imza sırrı: ' . $this->webhook_url(),
                    'desc_tip' => false),
            );
        }

        public function webhook_url()
        {
            return home_url('/wc-api/WC_Gateway_PGW');
        }

        /** Sipariş toplamını kuruşa çevirir (para birimine göre ondalık basamak farkı gözetir). */
        private function to_minor_units($amount, $currency)
        {
            $decimals = in_array(strtoupper($currency), array('TRY', 'USD', 'EUR', 'GBP'), true) ? 2 : wc_get_price_decimals();
            return (int) round(((float) $amount) * (10 ** $decimals));
        }

        private function api_request($method, $path, $body = null)
        {
            $args = array(
                'method' => $method,
                'headers' => array('Authorization' => 'Bearer ' . $this->pgw_api_key, 'Content-Type' => 'application/json'),
                'timeout' => 20,
            );
            if ($body !== null) {
                $args['body'] = wp_json_encode($body);
            }
            $res = wp_remote_request($this->pgw_api_base . $path, $args);
            if (is_wp_error($res)) {
                return array(null, $res->get_error_message());
            }
            $code = wp_remote_retrieve_response_code($res);
            $data = json_decode(wp_remote_retrieve_body($res), true);
            if ($code >= 400) {
                $msg = isset($data['error']['message']) ? $data['error']['message'] : (isset($data['message']) ? $data['message'] : ('HTTP ' . $code));
                return array(null, $msg);
            }
            return array($data, null);
        }

        /** Ödeme başlatılır: barındırılan ödeme sayfası oturumu oluşturulup müşteri oraya yönlendirilir. */
        public function process_payment($order_id)
        {
            $order = wc_get_order($order_id);
            if (!$order) {
                wc_add_notice('Sipariş bulunamadı.', 'error');
                return array('result' => 'fail');
            }
            if (!$this->pgw_api_key) {
                wc_add_notice('Ödeme yöntemi yapılandırılmamış: API anahtarı eksik.', 'error');
                return array('result' => 'fail');
            }

            list($session, $err) = $this->api_request('POST', '/v1/checkout/sessions', array(
                'amount' => $this->to_minor_units($order->get_total(), $order->get_currency()),
                'currency' => $order->get_currency(),
                'merchantOrderId' => (string) $order->get_id(),
                'description' => sprintf('Sipariş #%s', $order->get_order_number()),
                'customer' => array(
                    'name' => trim($order->get_billing_first_name() . ' ' . $order->get_billing_last_name()),
                    'email' => $order->get_billing_email(),
                    'phone' => $order->get_billing_phone(),
                ),
                'returnUrl' => $this->get_return_url($order),
                'metadata' => array('woocommerce_order_id' => $order->get_id(), 'site' => home_url()),
                'expiresInMinutes' => 120,
            ));

            if ($err || empty($session['url'])) {
                wc_add_notice('Ödeme sayfası oluşturulamadı: ' . ($err ?: 'bilinmeyen hata'), 'error');
                return array('result' => 'fail');
            }

            $order->update_status('pending', 'PaymentGateway ödeme sayfasına yönlendirildi (oturum: ' . $session['id'] . ').');
            $order->update_meta_data('_pgw_checkout_session_id', $session['id']);
            $order->update_meta_data('_pgw_amount', $this->to_minor_units($order->get_total(), $order->get_currency()));
            $order->update_meta_data('_pgw_currency', $order->get_currency());
            $order->save();

            return array('result' => 'success', 'redirect' => $session['url']);
        }

        public function get_return_url($order)
        {
            return $order->get_checkout_order_received_url();
        }

        public function thankyou_page($order_id)
        {
            $order = wc_get_order($order_id);
            if ($order && $order->has_status(array('pending', 'on-hold'))) {
                echo '<p>' . esc_html__('Ödemeniz onaylandığında siparişiniz otomatik güncellenecektir. Bu birkaç saniye sürebilir; sayfayı yenileyebilirsiniz.', 'payment-gateway-tr') . '</p>';
            }
        }

        /**
         * Webhook: PaymentGateway'den gelen imzalı bildirimi doğrular ve siparişi günceller.
         * Doğrulama: HMAC-SHA256(sır, "<t>.<ham gövde>") — bkz. https://paymentgateway.com.tr/docs/webhooks
         */
        public function handle_webhook()
        {
            $body = file_get_contents('php://input');
            $sigHeader = isset($_SERVER['HTTP_X_PGW_SIGNATURE']) ? sanitize_text_field(wp_unslash($_SERVER['HTTP_X_PGW_SIGNATURE'])) : '';

            if (!$this->pgw_webhook_secret || !$this->verify_signature($sigHeader, $body, $this->pgw_webhook_secret)) {
                status_header(401);
                echo 'invalid signature';
                exit;
            }

            $event = json_decode($body, true);
            $type = isset($event['type']) ? $event['type'] : '';
            $data = isset($event['data']) ? $event['data'] : array();

            if (strpos($type, 'payment.') === 0 && !empty($data['merchantOrderId'])) {
                $order = wc_get_order((int) $data['merchantOrderId']);
                if ($order) {
                    $this->apply_payment_status($order, $data);
                }
            }

            status_header(200);
            echo 'OK';
            exit;
        }

        private function verify_signature($header, $body, $secret)
        {
            if (!$header || !preg_match('/^t=(\d+),v1=([0-9a-f]+)$/', $header, $m)) {
                return false;
            }
            $t = (int) $m[1];
            $sig = $m[2];
            if (abs(time() - $t) > 300) { // ±5 dakika: tekrar saldırısı koruması
                return false;
            }
            $expected = hash_hmac('sha256', $t . '.' . $body, $secret);
            return hash_equals($expected, $sig);
        }

        private function apply_payment_status($order, $data)
        {
            $status = isset($data['status']) ? $data['status'] : '';
            $paymentId = isset($data['id']) ? $data['id'] : '';

            // Aynı olay birden fazla kez gelebilir; WooCommerce durum geçişleri zaten idempotenttir.
            switch ($status) {
                case 'captured':
                case 'authorized':
                    // Tahsil edilen tutar ve para birimi siparişle eşleşmeli (oturum açılırken kaydedilen değerler).
                    $want = (int) $order->get_meta('_pgw_amount');
                    $cur = (string) $order->get_meta('_pgw_currency');
                    if (($want && (int) (isset($data['amount']) ? $data['amount'] : 0) !== $want) || ($cur && strtoupper((string) (isset($data['currency']) ? $data['currency'] : '')) !== strtoupper($cur))) {
                        $order->add_order_note(sprintf('PaymentGateway: tutar/para birimi eşleşmedi, sipariş güncellenmedi (%s).', $paymentId));
                        break;
                    }
                    if (!$order->is_paid()) {
                        $order->payment_complete($paymentId);
                        $order->add_order_note(sprintf('PaymentGateway: ödeme tahsil edildi (%s).', $paymentId));
                    }
                    break;
                case 'declined':
                case 'failed':
                    if (!$order->has_status(array('failed', 'completed', 'processing'))) {
                        $order->update_status('failed', sprintf('PaymentGateway: ödeme başarısız (%s).', isset($data['error']['message']) ? $data['error']['message'] : $status));
                    }
                    break;
                case 'cancelled':
                    if (!$order->has_status(array('cancelled', 'completed', 'processing'))) {
                        $order->update_status('cancelled', 'PaymentGateway: ödeme iptal edildi.');
                    }
                    break;
                case 'refunded':
                    $order->update_status('refunded', 'PaymentGateway: ödeme tamamen iade edildi.');
                    break;
                case 'partially_refunded':
                    $order->add_order_note('PaymentGateway: ödeme kısmen iade edildi.');
                    break;
            }
        }
    }

    add_filter('woocommerce_payment_gateways', function ($gateways) {
        $gateways[] = 'WC_Gateway_PGW';
        return $gateways;
    });
}
