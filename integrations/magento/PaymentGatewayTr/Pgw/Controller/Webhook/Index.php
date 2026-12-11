<?php
namespace PaymentGatewayTr\Pgw\Controller\Webhook;

use Magento\Framework\App\CsrfAwareActionInterface;
use Magento\Framework\App\Action\HttpPostActionInterface;
use Magento\Framework\App\Request\InvalidRequestException;
use Magento\Framework\App\RequestInterface;
use Magento\Framework\Controller\Result\RawFactory;
use Magento\Sales\Model\OrderFactory;
use PaymentGatewayTr\Pgw\Helper\PgwApi;
use PaymentGatewayTr\Pgw\Model\Gateway;

/** Webhook: PaymentGateway'in imzalı ödeme bildirimi (X-Pgw-Signature). CSRF yerine imza ile korunur. */
class Index implements HttpPostActionInterface, CsrfAwareActionInterface
{
    private $request;
    private $raw;
    private $orders;
    private $gateway;

    public function __construct(RequestInterface $request, RawFactory $raw, OrderFactory $orders, Gateway $gateway)
    {
        $this->request = $request;
        $this->raw = $raw;
        $this->orders = $orders;
        $this->gateway = $gateway;
    }

    public function createCsrfValidationException(RequestInterface $request): ?InvalidRequestException
    {
        return null;
    }

    public function validateForCsrf(RequestInterface $request): ?bool
    {
        return true;
    }

    public function execute()
    {
        $res = $this->raw->create();
        $body = (string) $this->request->getContent();
        $sig = (string) $this->request->getHeader('X-Pgw-Signature');
        $event = PgwApi::verifyWebhook($body, $sig, $this->gateway->webhookSecret());
        if (!$event) {
            return $res->setHttpResponseCode(401)->setContents('invalid signature');
        }
        $data = isset($event['data']) && is_array($event['data']) ? $event['data'] : [];
        if (strpos((string) ($event['type'] ?? ''), 'payment.') === 0 && !empty($data['merchantOrderId'])) {
            $order = $this->orders->create()->loadByIncrementId((string) $data['merchantOrderId']);
            if ($order->getId()) {
                $this->gateway->settle($order, $data);
            }
        }
        return $res->setContents('OK');
    }
}
