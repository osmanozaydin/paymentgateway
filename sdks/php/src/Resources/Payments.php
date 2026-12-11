<?php

namespace PaymentGateway\Resources;

class Payments extends Resource
{
    /** 3D'de status "requires_action" ve nextAction döner; müşteriyi oraya yönlendirin. */
    public function create(array $params, array $opts = []): array
    {
        return $this->client->request('POST', '/v1/payments', $params, [], $opts);
    }

    public function retrieve(string $id): array
    {
        return $this->client->request('GET', '/v1/payments/' . self::id($id));
    }

    /** @param array{status?:string,q?:string,from?:string,to?:string,limit?:int,offset?:int} $params */
    public function all(array $params = []): array
    {
        return $this->client->request('GET', '/v1/payments', null, $params);
    }

    public function capture(string $id, ?int $amount = null, array $opts = []): array
    {
        return $this->client->request('POST', '/v1/payments/' . self::id($id) . '/capture', $amount === null ? [] : ['amount' => $amount], [], $opts);
    }

    public function cancel(string $id, array $opts = []): array
    {
        return $this->client->request('POST', '/v1/payments/' . self::id($id) . '/cancel', [], [], $opts);
    }

    public function refund(string $id, ?int $amount = null, array $opts = []): array
    {
        return $this->client->request('POST', '/v1/payments/' . self::id($id) . '/refund', $amount === null ? [] : ['amount' => $amount], [], $opts);
    }

    /** Bankadan güncel durumu sorgular. */
    public function query(string $id): array
    {
        return $this->client->request('POST', '/v1/payments/' . self::id($id) . '/query', []);
    }
}
