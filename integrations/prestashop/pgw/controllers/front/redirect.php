<?php
/**
 * Siparişi "ödeme bekleniyor" durumuyla oluşturur, ödeme oturumu açar ve müşteriyi ödeme sayfasına yönlendirir.
 */
class PgwRedirectModuleFrontController extends ModuleFrontController
{
    public $ssl = true;

    public function postProcess()
    {
        $cart = $this->context->cart;
        if (!$cart->id || $cart->id_customer == 0 || $cart->id_address_delivery == 0 || $cart->id_address_invoice == 0 || !$this->module->active) {
            Tools::redirect('index.php?controller=order&step=1');
        }
        $allowed = false;
        foreach (Module::getPaymentModules() as $m) {
            if ($m['name'] === 'pgw') {
                $allowed = true;
            }
        }
        $customer = new Customer($cart->id_customer);
        if (!$allowed || !Validate::isLoadedObject($customer)) {
            Tools::redirect('index.php?controller=order&step=1');
        }
        $currency = new Currency((int) $cart->id_currency);
        $total = (float) $cart->getOrderTotal(true, Cart::BOTH);
        $amount = PgwApi::toMinor($total, $currency->iso_code);

        $this->module->validateOrder((int) $cart->id, (int) Configuration::get('PGW_OS_PENDING'), $total, $this->module->displayName,
            null, array(), (int) $currency->id, false, $customer->secure_key);
        $idOrder = (int) $this->module->currentOrder;
        $order = new Order($idOrder);

        $back = $this->context->link->getModuleLink('pgw', 'validation', array('id_order' => $idOrder, 'key' => $customer->secure_key), true);
        $addr = new Address((int) $cart->id_address_invoice);
        list($s, $err) = $this->module->api()->createSession(array(
            'amount' => $amount,
            'currency' => $currency->iso_code,
            'merchantOrderId' => (string) $idOrder,
            'description' => 'Sipariş ' . $order->reference,
            'customer' => array('name' => trim($customer->firstname . ' ' . $customer->lastname), 'email' => $customer->email, 'phone' => $addr->phone_mobile ?: $addr->phone),
            'returnUrl' => $back,
            'metadata' => array('platform' => 'prestashop', 'prestashop_order_id' => $idOrder, 'reference' => $order->reference, 'shop' => Tools::getShopDomainSsl(true)),
            'expiresInMinutes' => 120,
        ), 'ps-' . $idOrder . '-' . $amount);

        if ($err || empty($s['url'])) {
            $order->setCurrentState((int) Configuration::get('PS_OS_ERROR'));
            $this->errors[] = 'Ödeme sayfası açılamadı: ' . ($err ?: '-');
            $this->redirectWithNotifications($this->context->link->getPageLink('order', true, null, array('step' => 3)));
            return;
        }
        $this->module->saveSession($idOrder, (string) $s['id'], $amount, $currency->iso_code);
        Tools::redirect($s['url']);
    }
}
