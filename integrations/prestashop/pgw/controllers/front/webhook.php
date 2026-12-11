<?php
/**
 * Webhook: PaymentGateway'in imzalı ödeme bildirimi (X-Pgw-Signature).
 */
class PgwWebhookModuleFrontController extends ModuleFrontController
{
    public $ssl = true;
    public $ajax = true;

    public function postProcess()
    {
        $body = (string) file_get_contents('php://input');
        $sig = isset($_SERVER['HTTP_X_PGW_SIGNATURE']) ? (string) $_SERVER['HTTP_X_PGW_SIGNATURE'] : '';
        $event = PgwApi::verifyWebhook($body, $sig, (string) Configuration::get('PGW_WEBHOOK_SECRET'));
        if (!$event) {
            http_response_code(401);
            exit('invalid signature');
        }
        $data = isset($event['data']) && is_array($event['data']) ? $event['data'] : array();
        $type = isset($event['type']) ? (string) $event['type'] : '';
        if (strpos($type, 'payment.') === 0 && !empty($data['merchantOrderId']) && ctype_digit((string) $data['merchantOrderId'])) {
            $this->module->settle((int) $data['merchantOrderId'], $data);
        }
        exit('OK');
    }
}
