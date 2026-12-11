<?php

namespace PaymentGateway\Resources;

class Bins extends Resource
{
    public function retrieve(string $bin): array
    {
        return $this->client->request('GET', '/v1/bins/' . self::id($bin));
    }
}
