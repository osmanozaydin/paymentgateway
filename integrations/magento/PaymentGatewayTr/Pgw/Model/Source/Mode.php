<?php
namespace PaymentGatewayTr\Pgw\Model\Source;

class Mode implements \Magento\Framework\Data\OptionSourceInterface
{
    public function toOptionArray()
    {
        return [['value' => 'test', 'label' => __('Test')], ['value' => 'live', 'label' => __('Canlı')]];
    }
}
