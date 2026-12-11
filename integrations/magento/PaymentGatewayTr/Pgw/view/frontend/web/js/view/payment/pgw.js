define(['uiComponent', 'Magento_Checkout/js/model/payment/renderer-list'], function (Component, rendererList) {
    'use strict';
    rendererList.push({ type: 'pgw', component: 'PaymentGatewayTr_Pgw/js/view/payment/method-renderer/pgw-method' });
    return Component.extend({});
});
