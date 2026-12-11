<?php
/**
 * PaymentGateway.com.tr — PrestaShop 8 ödeme modülü.
 *
 * Kart verisi mağazaya hiç uğramaz: sipariş "ödeme bekleniyor" durumuyla oluşturulur, müşteri barındırılan ödeme
 * sayfasına yönlendirilir; sonuç imzalı webhook ile (ve dönüşte sunucudan sunucuya sorgu ile) siparişe işlenir.
 */
if (!defined('_PS_VERSION_')) {
    exit;
}

require_once __DIR__ . '/classes/PgwApi.php';

use PrestaShop\PrestaShop\Core\Payment\PaymentOption;

class Pgw extends PaymentModule
{
    const CONF = array('PGW_MODE', 'PGW_TEST_API_KEY', 'PGW_LIVE_API_KEY', 'PGW_WEBHOOK_SECRET', 'PGW_TITLE');

    public function __construct()
    {
        $this->name = 'pgw';
        $this->tab = 'payments_gateways';
        $this->version = '1.0.0';
        $this->author = 'PaymentGateway.com.tr';
        $this->need_instance = 0;
        $this->ps_versions_compliancy = array('min' => '8.0.0', 'max' => _PS_VERSION_);
        $this->bootstrap = true;
        $this->controllers = array('redirect', 'validation', 'webhook');
        $this->currencies = true;
        $this->currencies_mode = 'checkbox';
        parent::__construct();
        $this->displayName = 'PaymentGateway.com.tr';
        $this->description = 'Barındırılan güvenli ödeme sayfasıyla kart, taksit, Google Pay ve Apple Pay tahsilatı.';
        $this->confirmUninstall = 'Modül kaldırılsın mı? Mevcut siparişler etkilenmez.';
    }

    public function install()
    {
        return parent::install()
            && $this->registerHook('paymentOptions')
            && $this->registerHook('displayPaymentReturn')
            && $this->installDb()
            && $this->installOrderState()
            && Configuration::updateValue('PGW_MODE', 'test')
            && Configuration::updateValue('PGW_TITLE', 'Kredi / Banka Kartı');
    }

    public function uninstall()
    {
        foreach (self::CONF as $k) {
            Configuration::deleteByName($k);
        }
        return parent::uninstall(); // pgw_session tablosu ve sipariş durumu, geçmiş siparişler için bilerek bırakılır
    }

    private function installDb()
    {
        return Db::getInstance()->execute('CREATE TABLE IF NOT EXISTS `' . _DB_PREFIX_ . 'pgw_session` (
            `id_order` INT UNSIGNED NOT NULL,
            `session_id` VARCHAR(64) NOT NULL,
            `amount` BIGINT NOT NULL,
            `currency` CHAR(3) NOT NULL,
            `date_add` DATETIME NOT NULL,
            PRIMARY KEY (`id_order`)
        ) ENGINE=' . _MYSQL_ENGINE_ . ' DEFAULT CHARSET=utf8mb4');
    }

    private function installOrderState()
    {
        $id = (int) Configuration::get('PGW_OS_PENDING');
        if ($id && Validate::isLoadedObject(new OrderState($id))) {
            return true;
        }
        $state = new OrderState();
        foreach (Language::getLanguages(false) as $l) {
            $state->name[$l['id_lang']] = 'Ödeme bekleniyor (PaymentGateway)';
        }
        $state->color = '#4169E1';
        $state->module_name = $this->name;
        $state->send_email = false;
        $state->logable = false;
        $state->unremovable = true;
        if (!$state->add()) {
            return false;
        }
        return Configuration::updateValue('PGW_OS_PENDING', (int) $state->id);
    }

    public function api()
    {
        $mode = Configuration::get('PGW_MODE') === 'live' ? 'LIVE' : 'TEST';
        return new PgwApi((string) Configuration::get('PGW_' . $mode . '_API_KEY'), 'pgw-prestashop');
    }

    public function hookPaymentOptions($params)
    {
        $mode = Configuration::get('PGW_MODE') === 'live' ? 'LIVE' : 'TEST';
        if (!$this->active || !Configuration::get('PGW_' . $mode . '_API_KEY') || !Configuration::get('PGW_WEBHOOK_SECRET')) {
            return array();
        }
        $opt = new PaymentOption();
        $opt->setModuleName($this->name)
            ->setCallToActionText((string) (Configuration::get('PGW_TITLE') ?: 'Kredi / Banka Kartı'))
            ->setAdditionalInformation('<p>Kart bilgilerinizi PaymentGateway güvenli ödeme sayfasında gireceksiniz. Google Pay / Apple Pay de bu sayfada sunulabilir.</p>')
            ->setAction($this->context->link->getModuleLink($this->name, 'redirect', array(), true));
        return array($opt);
    }

    public function hookDisplayPaymentReturn($params)
    {
        if (!$this->active || empty($params['order'])) {
            return '';
        }
        $order = $params['order'];
        $this->context->smarty->assign(array(
            'pgw_paid' => (int) $order->getCurrentState() === (int) Configuration::get('PS_OS_PAYMENT'),
            'pgw_reference' => $order->reference,
        ));
        return $this->fetch('module:pgw/views/templates/hook/payment_return.tpl');
    }

    /** Ödeme kaydını yazar / okur. */
    public function saveSession($idOrder, $sessionId, $amount, $currency)
    {
        return Db::getInstance()->execute('REPLACE INTO `' . _DB_PREFIX_ . 'pgw_session` (`id_order`, `session_id`, `amount`, `currency`, `date_add`) VALUES ('
            . (int) $idOrder . ', \'' . pSQL($sessionId) . '\', ' . (int) $amount . ', \'' . pSQL($currency) . '\', NOW())');
    }

    public function getSession($idOrder)
    {
        $row = Db::getInstance()->getRow('SELECT * FROM `' . _DB_PREFIX_ . 'pgw_session` WHERE `id_order` = ' . (int) $idOrder);
        return $row ?: null;
    }

    /**
     * Siparişi ödeme durumuna göre günceller (idempotent). $payment verilmezse API'den sorgulanır.
     * @return bool sipariş ödenmiş mi
     */
    public function settle($idOrder, $payment = null)
    {
        $order = new Order((int) $idOrder);
        $rec = $this->getSession($idOrder);
        if (!Validate::isLoadedObject($order) || $order->module !== $this->name || !$rec) {
            return false;
        }
        if ($payment === null) {
            $payment = $this->api()->sessionPayment($rec['session_id']);
            if (!$payment) {
                return false;
            }
        }
        $paid = (int) Configuration::get('PS_OS_PAYMENT');
        $error = (int) Configuration::get('PS_OS_ERROR');
        $current = (int) $order->getCurrentState();
        if (PgwApi::isPaid($payment, (int) $rec['amount'], $rec['currency'])) {
            if ($current !== $paid && !$order->hasBeenPaid()) {
                $order->setCurrentState($paid);
                $pays = $order->getOrderPaymentCollection();
                foreach ($pays as $p) {
                    if (!$p->transaction_id && !empty($payment['id'])) {
                        $p->transaction_id = $payment['id'];
                        $p->update();
                    }
                }
            }
            return true;
        }
        if (PgwApi::isFailed($payment) && $current === (int) Configuration::get('PGW_OS_PENDING')) {
            $order->setCurrentState($error);
        }
        return $current === $paid || $order->hasBeenPaid();
    }

    public function getContent()
    {
        $out = '';
        if (Tools::isSubmit('submitPgw')) {
            $mode = Tools::getValue('PGW_MODE') === 'live' ? 'live' : 'test';
            Configuration::updateValue('PGW_MODE', $mode);
            Configuration::updateValue('PGW_TITLE', Tools::getValue('PGW_TITLE'));
            foreach (array('PGW_TEST_API_KEY', 'PGW_LIVE_API_KEY', 'PGW_WEBHOOK_SECRET') as $k) {
                $v = trim((string) Tools::getValue($k));
                if ($v !== '') { // boş bırakılan gizli alan mevcut değeri korur
                    Configuration::updateValue($k, $v);
                }
            }
            $out .= $this->displayConfirmation('Ayarlar kaydedildi.');
        }
        $webhook = $this->context->link->getModuleLink($this->name, 'webhook', array(), true);
        $out .= $this->displayInformation('Panel → Geliştirici → Webhook\'lar bölümünde şu adres için bir uç nokta oluşturun ve imza sırrını aşağıya girin: ' . $webhook);

        $form = array('form' => array(
            'legend' => array('title' => 'PaymentGateway.com.tr', 'icon' => 'icon-credit-card'),
            'input' => array(
                array('type' => 'select', 'label' => 'Mod', 'name' => 'PGW_MODE', 'options' => array('query' => array(array('id' => 'test', 'name' => 'Test'), array('id' => 'live', 'name' => 'Canlı')), 'id' => 'id', 'name' => 'name')),
                array('type' => 'text', 'label' => 'Ödeme adımındaki başlık', 'name' => 'PGW_TITLE'),
                array('type' => 'password', 'label' => 'Test API anahtarı', 'name' => 'PGW_TEST_API_KEY', 'desc' => 'Boş bırakırsanız kayıtlı değer korunur.'),
                array('type' => 'password', 'label' => 'Canlı API anahtarı', 'name' => 'PGW_LIVE_API_KEY', 'desc' => 'Boş bırakırsanız kayıtlı değer korunur.'),
                array('type' => 'password', 'label' => 'Webhook imza sırrı', 'name' => 'PGW_WEBHOOK_SECRET', 'desc' => 'Ödeme sonucu bununla doğrulanır. Boş bırakırsanız kayıtlı değer korunur.'),
            ),
            'submit' => array('title' => 'Kaydet'),
        ));
        $h = new HelperForm();
        $h->module = $this;
        $h->name_controller = $this->name;
        $h->token = Tools::getAdminTokenLite('AdminModules');
        $h->currentIndex = AdminController::$currentIndex . '&configure=' . $this->name;
        $h->submit_action = 'submitPgw';
        $h->fields_value = array(
            'PGW_MODE' => Configuration::get('PGW_MODE') ?: 'test',
            'PGW_TITLE' => Configuration::get('PGW_TITLE'),
            'PGW_TEST_API_KEY' => '', 'PGW_LIVE_API_KEY' => '', 'PGW_WEBHOOK_SECRET' => '',
        );
        return $out . $h->generateForm(array($form));
    }
}
