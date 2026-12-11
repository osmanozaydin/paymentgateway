<?php
/**
 * Müşteri ödeme sayfasından döner. Sonuç sunucudan sunucuya doğrulanır; tarayıcı parametrelerine güvenilmez.
 */
class PgwValidationModuleFrontController extends ModuleFrontController
{
    public $ssl = true;

    public function postProcess()
    {
        $idOrder = (int) Tools::getValue('id_order');
        $order = new Order($idOrder);
        $customer = Validate::isLoadedObject($order) ? new Customer((int) $order->id_customer) : null;
        if (!$customer || !hash_equals((string) $customer->secure_key, (string) Tools::getValue('key'))) {
            Tools::redirect('index.php?controller=order&step=1');
        }
        $this->module->settle($idOrder);
        Tools::redirect('index.php?controller=order-confirmation&id_cart=' . (int) $order->id_cart . '&id_module=' . (int) $this->module->id
            . '&id_order=' . $idOrder . '&key=' . $customer->secure_key);
    }
}
