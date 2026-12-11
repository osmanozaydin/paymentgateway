<?php
namespace PaymentGatewayTr\Pgw\Model;

/**
 * Yönlendirmeli ödeme yöntemi: sipariş "pending_payment" olarak oluşturulur, ödeme barındırılan sayfada alınır.
 */
class Pgw extends \Magento\Payment\Model\Method\AbstractMethod
{
    const CODE = 'pgw';

    protected $_code = self::CODE;
    protected $_isGateway = false;
    protected $_isInitializeNeeded = true;
    protected $_canUseInternal = false;
    protected $_canUseCheckout = true;
    protected $_canCapture = false;
    protected $_canRefund = false;

    public function initialize($paymentAction, $stateObject)
    {
        $stateObject->setState(\Magento\Sales\Model\Order::STATE_PENDING_PAYMENT);
        $stateObject->setStatus(\Magento\Sales\Model\Order::STATE_PENDING_PAYMENT);
        $stateObject->setIsNotified(false);
        return $this;
    }

    public function isAvailable(\Magento\Quote\Api\Data\CartInterface $quote = null)
    {
        $mode = $this->getConfigData('mode') === 'live' ? 'live' : 'test';
        if (!$this->getConfigData($mode . '_api_key') || !$this->getConfigData('webhook_secret')) {
            return false;
        }
        return parent::isAvailable($quote);
    }
}
