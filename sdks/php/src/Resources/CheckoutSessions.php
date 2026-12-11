<?php

namespace PaymentGateway\Resources;

class CheckoutSessions extends Resource
{
    /** Barındırılan ödeme sayfası oluşturur; müşteriyi $session['url'] adresine yönlendirin. */
    public function create(array $params, array $opts = []): array
    {
        return $this->client->request('POST', '/v1/checkout/sessions', $params, [], $opts);
    }

    public function retrieve(string $id): array
    {
        return $this->client->request('GET', '/v1/checkout/sessions/' . self::id($id));
    }
}
