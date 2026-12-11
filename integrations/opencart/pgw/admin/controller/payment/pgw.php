<?php
namespace Opencart\Admin\Controller\Extension\Pgw\Payment;

/**
 * PaymentGateway.com.tr ödeme yöntemi — yönetim ayarları.
 */
class Pgw extends \Opencart\System\Engine\Controller
{
    private function sep(): string
    {
        return version_compare(VERSION, '4.0.2.0', '>=') ? '.' : '|';
    }

    public function index(): void
    {
        $this->load->language('extension/pgw/payment/pgw');
        $this->document->setTitle($this->language->get('heading_title'));
        $token = 'user_token=' . $this->session->data['user_token'];

        $data['breadcrumbs'] = [
            ['text' => $this->language->get('text_home'), 'href' => $this->url->link('common/dashboard', $token)],
            ['text' => $this->language->get('text_extension'), 'href' => $this->url->link('marketplace/extension', $token . '&type=payment')],
            ['text' => $this->language->get('heading_title'), 'href' => $this->url->link('extension/pgw/payment/pgw', $token)],
        ];
        $data['save'] = $this->url->link('extension/pgw/payment/pgw' . $this->sep() . 'save', $token);
        $data['back'] = $this->url->link('marketplace/extension', $token . '&type=payment');

        foreach (['status', 'mode', 'test_api_key', 'live_api_key', 'webhook_secret', 'order_status_id', 'failed_status_id', 'geo_zone_id', 'sort_order', 'title'] as $k) {
            $data['payment_pgw_' . $k] = $this->config->get('payment_pgw_' . $k);
        }
        if (!$data['payment_pgw_mode']) {
            $data['payment_pgw_mode'] = 'test';
        }
        $catalog = defined('HTTP_CATALOG') ? HTTP_CATALOG : HTTP_SERVER;
        $data['webhook_url'] = rtrim($catalog, '/') . '/index.php?route=extension/pgw/payment/pgw' . $this->sep() . 'callback';

        $this->load->model('localisation/order_status');
        $data['order_statuses'] = $this->model_localisation_order_status->getOrderStatuses();
        $this->load->model('localisation/geo_zone');
        $data['geo_zones'] = $this->model_localisation_geo_zone->getGeoZones();

        $data['header'] = $this->load->controller('common/header');
        $data['column_left'] = $this->load->controller('common/column_left');
        $data['footer'] = $this->load->controller('common/footer');
        $this->response->setOutput($this->load->view('extension/pgw/payment/pgw', $data));
    }

    public function save(): void
    {
        $this->load->language('extension/pgw/payment/pgw');
        $json = [];
        if (!$this->user->hasPermission('modify', 'extension/pgw/payment/pgw')) {
            $json['error']['warning'] = $this->language->get('error_permission');
        }
        $post = $this->request->post;
        $mode = ($post['payment_pgw_mode'] ?? 'test') === 'live' ? 'live' : 'test';
        $key = trim((string) ($post['payment_pgw_' . $mode . '_api_key'] ?? ''));
        if (!empty($post['payment_pgw_status']) && $key === '') {
            $json['error']['payment_pgw_' . $mode . '_api_key'] = $this->language->get('error_api_key');
        }
        if (!empty($post['payment_pgw_status']) && trim((string) ($post['payment_pgw_webhook_secret'] ?? '')) === '') {
            $json['error']['payment_pgw_webhook_secret'] = $this->language->get('error_webhook_secret');
        }
        if (!$json) {
            $this->load->model('setting/setting');
            $this->model_setting_setting->editSetting('payment_pgw', $post);
            $json['success'] = $this->language->get('text_success');
        }
        $this->response->addHeader('Content-Type: application/json');
        $this->response->setOutput(json_encode($json));
    }

    public function install(): void
    {
        $this->db->query("CREATE TABLE IF NOT EXISTS `" . DB_PREFIX . "pgw_session` (
            `order_id` INT(11) NOT NULL,
            `session_id` VARCHAR(64) NOT NULL,
            `amount` BIGINT NOT NULL,
            `currency` CHAR(3) NOT NULL,
            `date_added` DATETIME NOT NULL,
            PRIMARY KEY (`order_id`)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
    }

    public function uninstall(): void
    {
        // Ödeme kayıtları siparişlerle ilişkili olduğundan tablo bilerek silinmez.
    }
}
