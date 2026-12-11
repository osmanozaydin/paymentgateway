<?php

namespace PaymentGateway\Resources;

class Cards extends Resource
{
    public function create(array $params, array $opts = []): array
    {
        return $this->client->request('POST', '/v1/cards', $params, [], $opts);
    }

    public function all(array $params = []): array
    {
        return $this->client->request('GET', '/v1/cards', null, $params);
    }

    public function retrieve(string $id): array
    {
        return $this->client->request('GET', '/v1/cards/' . self::id($id));
    }

    public function delete(string $id): array
    {
        return $this->client->request('DELETE', '/v1/cards/' . self::id($id));
    }
}
