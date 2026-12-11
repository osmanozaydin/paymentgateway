<?php

namespace PaymentGateway\Resources;

class Recurring extends Resource
{
    public function create(array $params, array $opts = []): array
    {
        return $this->client->request('POST', '/v1/recurring', $params, [], $opts);
    }

    public function all(array $params = []): array
    {
        return $this->client->request('GET', '/v1/recurring', null, $params);
    }

    public function retrieve(string $id): array
    {
        return $this->client->request('GET', '/v1/recurring/' . self::id($id));
    }

    public function update(string $id, array $params): array
    {
        return $this->client->request('PATCH', '/v1/recurring/' . self::id($id), $params);
    }

    public function pause(string $id): array
    {
        return $this->client->request('POST', '/v1/recurring/' . self::id($id) . '/pause', []);
    }

    public function resume(string $id): array
    {
        return $this->client->request('POST', '/v1/recurring/' . self::id($id) . '/resume', []);
    }

    public function cancel(string $id): array
    {
        return $this->client->request('POST', '/v1/recurring/' . self::id($id) . '/cancel', []);
    }
}
