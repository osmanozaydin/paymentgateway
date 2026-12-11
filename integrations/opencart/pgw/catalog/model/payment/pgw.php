<?php
namespace Opencart\Catalog\Model\Extension\Pgw\Payment;

class Pgw extends \Opencart\System\Engine\Model
{
    private function available(array $address): bool
    {
        if (!$this->config->get('payment_pgw_status')) {
            return false;
        }
        $zone = (int) $this->config->get('payment_pgw_geo_zone_id');
        if (!$zone) {
            return true;
        }
        if (empty($address['country_id'])) {
            return false;
        }
        $q = $this->db->query("SELECT 1 FROM `" . DB_PREFIX . "zone_to_geo_zone` WHERE `geo_zone_id` = '" . $zone . "' AND `country_id` = '" . (int) $address['country_id'] . "' AND (`zone_id` = '" . (int) ($address['zone_id'] ?? 0) . "' OR `zone_id` = '0')");
        return (bool) $q->num_rows;
    }

    private function title(): string
    {
        return (string) ($this->config->get('payment_pgw_title') ?: 'Kredi / Banka Kartı');
    }

    /** OpenCart 4.0.2+ */
    public function getMethods(array $address = []): array
    {
        if (!$this->available($address)) {
            return [];
        }
        return [
            'code' => 'pgw',
            'name' => $this->title(),
            'option' => ['pgw' => ['code' => 'pgw.pgw', 'name' => $this->title()]],
            'sort_order' => (int) $this->config->get('payment_pgw_sort_order'),
        ];
    }

    /** OpenCart 4.0.0 – 4.0.1 */
    public function getMethod(array $address = []): array
    {
        if (!$this->available($address)) {
            return [];
        }
        return ['code' => 'pgw', 'title' => $this->title(), 'sort_order' => (int) $this->config->get('payment_pgw_sort_order')];
    }

    public function saveSession(int $orderId, string $sessionId, int $amount, string $currency): void
    {
        $this->db->query("REPLACE INTO `" . DB_PREFIX . "pgw_session` SET `order_id` = '" . $orderId . "', `session_id` = '" . $this->db->escape($sessionId) . "', `amount` = '" . (int) $amount . "', `currency` = '" . $this->db->escape($currency) . "', `date_added` = NOW()");
    }

    public function getSession(int $orderId): array
    {
        $q = $this->db->query("SELECT * FROM `" . DB_PREFIX . "pgw_session` WHERE `order_id` = '" . $orderId . "'");
        return $q->row ?: [];
    }
}
