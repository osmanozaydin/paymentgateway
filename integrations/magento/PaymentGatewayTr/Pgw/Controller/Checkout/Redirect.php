<?php
namespace PaymentGatewayTr\Pgw\Controller\Checkout;

use Magento\Checkout\Model\Session as CheckoutSession;
use Magento\Framework\App\Action\HttpGetActionInterface;
use Magento\Framework\Controller\Result\RedirectFactory;
use Magento\Framework\Message\ManagerInterface;
use Magento\Framework\UrlInterface;
use Magento\Sales\Model\Order;
use PaymentGatewayTr\Pgw\Helper\PgwApi;
use PaymentGatewayTr\Pgw\Model\Gateway;
use PaymentGatewayTr\Pgw\Model\Pgw;

/** Sipariş verildikten sonra ödeme oturumu açar ve müşteriyi ödeme sayfasına yönlendirir. */
class Redirect implements HttpGetActionInterface
{
    private $checkout;
    private $redirects;
    private $gateway;
    private $url;
    private $messages;

    public function __construct(CheckoutSession $checkout, RedirectFactory $redirects, Gateway $gateway, UrlInterface $url, ManagerInterface $messages)
    {
        $this->checkout = $checkout;
        $this->redirects = $redirects;
        $this->gateway = $gateway;
        $this->url = $url;
        $this->messages = $messages;
    }

    public function execute()
    {
        $res = $this->redirects->create();
        $order = $this->checkout->getLastRealOrder();
        if (!$order || !$order->getId() || $order->getPayment()->getMethod() !== Pgw::CODE || $order->getState() !== Order::STATE_PENDING_PAYMENT) {
            return $res->setPath('checkout/cart');
        }
        $currency = (string) $order->getOrderCurrencyCode();
        $amount = PgwApi::toMinor($order->getGrandTotal(), $currency);
        $back = $this->url->getUrl('pgw/checkout/back', ['_secure' => true, '_query' => ['order' => $order->getIncrementId(), 'key' => $order->getProtectCode()]]);
        $addr = $order->getBillingAddress();
        list($s, $err) = $this->gateway->api($order->getStoreId())->createSession([
            'amount' => $amount,
            'currency' => $currency,
            'merchantOrderId' => (string) $order->getIncrementId(),
            'description' => 'Sipariş #' . $order->getIncrementId(),
            'customer' => [
                'name' => trim($order->getCustomerFirstname() . ' ' . $order->getCustomerLastname()),
                'email' => $order->getCustomerEmail(),
                'phone' => $addr ? $addr->getTelephone() : '',
            ],
            'returnUrl' => $back,
            'metadata' => ['platform' => 'magento', 'magento_order' => $order->getIncrementId(), 'store' => $this->url->getBaseUrl()],
            'expiresInMinutes' => 120,
        ], 'mg-' . $order->getIncrementId() . '-' . $amount);

        if ($err || empty($s['url'])) {
            $order->registerCancellation(__('PaymentGateway: ödeme sayfası açılamadı (%1).', $err ?: '-'))->save();
            $this->checkout->restoreQuote();
            $this->messages->addErrorMessage(__('Ödeme sayfası açılamadı: %1', $err ?: '-'));
            return $res->setPath('checkout/cart');
        }
        $p = $order->getPayment();
        $p->setAdditionalInformation('pgw_session_id', (string) $s['id']);
        $p->setAdditionalInformation('pgw_amount', $amount);
        $p->setAdditionalInformation('pgw_currency', $currency);
        $order->addCommentToStatusHistory(__('PaymentGateway ödeme sayfasına yönlendirildi (oturum: %1).', $s['id']));
        $order->save();
        return $res->setUrl($s['url']);
    }
}
