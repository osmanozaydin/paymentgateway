<?php
namespace PaymentGatewayTr\Pgw\Controller\Checkout;

use Magento\Checkout\Model\Session as CheckoutSession;
use Magento\Framework\App\Action\HttpGetActionInterface;
use Magento\Framework\App\RequestInterface;
use Magento\Framework\Controller\Result\RedirectFactory;
use Magento\Framework\Message\ManagerInterface;
use Magento\Sales\Model\OrderFactory;
use PaymentGatewayTr\Pgw\Model\Gateway;

/** Müşteri ödeme sayfasından döner. Sonuç sunucudan sunucuya doğrulanır; tarayıcı parametrelerine güvenilmez. */
class Back implements HttpGetActionInterface
{
    private $request;
    private $orders;
    private $gateway;
    private $redirects;
    private $checkout;
    private $messages;

    public function __construct(RequestInterface $request, OrderFactory $orders, Gateway $gateway, RedirectFactory $redirects, CheckoutSession $checkout, ManagerInterface $messages)
    {
        $this->request = $request;
        $this->orders = $orders;
        $this->gateway = $gateway;
        $this->redirects = $redirects;
        $this->checkout = $checkout;
        $this->messages = $messages;
    }

    public function execute()
    {
        $res = $this->redirects->create();
        $order = $this->orders->create()->loadByIncrementId((string) $this->request->getParam('order'));
        if (!$order->getId() || !hash_equals((string) $order->getProtectCode(), (string) $this->request->getParam('key'))) {
            return $res->setPath('checkout/cart');
        }
        if ($this->gateway->settle($order)) {
            return $res->setPath('checkout/onepage/success');
        }
        if ($order->getState() === \Magento\Sales\Model\Order::STATE_PENDING_PAYMENT) {
            // Henüz sonuçlanmamış (ör. banka ek doğrulaması): webhook geldiğinde sipariş güncellenir.
            $this->messages->addNoticeMessage(__('Ödemeniz doğrulanıyor. Onaylandığında siparişiniz otomatik güncellenecek.'));
            return $res->setPath('checkout/onepage/success');
        }
        $this->checkout->restoreQuote();
        $this->messages->addErrorMessage(__('Ödemeniz tamamlanmadı. Tekrar deneyebilir ya da başka bir yöntem seçebilirsiniz.'));
        return $res->setPath('checkout/cart');
    }
}
