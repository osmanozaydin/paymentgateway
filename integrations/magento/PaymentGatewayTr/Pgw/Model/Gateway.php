<?php
namespace PaymentGatewayTr\Pgw\Model;

use Magento\Framework\App\Config\ScopeConfigInterface;
use Magento\Framework\DB\TransactionFactory;
use Magento\Framework\Encryption\EncryptorInterface;
use Magento\Sales\Model\Order;
use Magento\Store\Model\ScopeInterface;
use PaymentGatewayTr\Pgw\Helper\PgwApi;

/**
 * API erişimi ve siparişin ödeme durumuna göre güncellenmesi (idempotent).
 */
class Gateway
{
    private $config;
    private $encryptor;
    private $transactions;

    public function __construct(ScopeConfigInterface $config, EncryptorInterface $encryptor, TransactionFactory $transactions)
    {
        $this->config = $config;
        $this->encryptor = $encryptor;
        $this->transactions = $transactions;
    }

    private function secret($field, $storeId)
    {
        $v = (string) $this->config->getValue('payment/pgw/' . $field, ScopeInterface::SCOPE_STORE, $storeId);
        return $v === '' ? '' : (string) $this->encryptor->decrypt($v);
    }

    public function api($storeId = null)
    {
        $mode = $this->config->getValue('payment/pgw/mode', ScopeInterface::SCOPE_STORE, $storeId) === 'live' ? 'live' : 'test';
        return new PgwApi($this->secret($mode . '_api_key', $storeId), 'pgw-magento');
    }

    public function webhookSecret($storeId = null)
    {
        return $this->secret('webhook_secret', $storeId);
    }

    /**
     * @param array|null $payment verilmezse API'den sorgulanır
     * @return bool sipariş ödenmiş mi
     */
    public function settle(Order $order, $payment = null)
    {
        $info = $order->getPayment();
        if (!$info || $info->getMethod() !== Pgw::CODE) {
            return false;
        }
        $sessionId = (string) $info->getAdditionalInformation('pgw_session_id');
        $amount = (int) $info->getAdditionalInformation('pgw_amount');
        $currency = (string) $info->getAdditionalInformation('pgw_currency');
        if ($sessionId === '') {
            return false;
        }
        if ($payment === null) {
            $payment = $this->api($order->getStoreId())->sessionPayment($sessionId);
            if (!$payment) {
                return false;
            }
        }
        if (PgwApi::isPaid($payment, $amount, $currency)) {
            if ($order->getState() === Order::STATE_PENDING_PAYMENT || $order->getState() === Order::STATE_NEW) {
                $paymentId = (string) ($payment['id'] ?? '');
                $info->setLastTransId($paymentId)->setTransactionId($paymentId)->setAdditionalInformation('pgw_payment_id', $paymentId);
                $order->setState(Order::STATE_PROCESSING)->setStatus($order->getConfig()->getStateDefaultStatus(Order::STATE_PROCESSING));
                $order->addCommentToStatusHistory(__('PaymentGateway: ödeme alındı (%1).', $paymentId), false, true);
                if ($order->canInvoice()) {
                    $invoice = $order->prepareInvoice();
                    $invoice->setRequestedCaptureCase(\Magento\Sales\Model\Order\Invoice::CAPTURE_OFFLINE);
                    $invoice->setTransactionId($paymentId);
                    $invoice->register();
                    $this->transactions->create()->addObject($invoice)->addObject($order)->save();
                } else {
                    $order->save();
                }
            }
            return true;
        }
        if (PgwApi::isFailed($payment) && $order->getState() === Order::STATE_PENDING_PAYMENT) {
            $msg = $payment['error']['message'] ?? $payment['status'];
            $order->registerCancellation(__('PaymentGateway: ödeme başarısız (%1).', $msg));
            $order->save();
        }
        return $order->getState() === Order::STATE_PROCESSING || $order->getState() === Order::STATE_COMPLETE;
    }
}
