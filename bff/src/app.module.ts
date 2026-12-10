import { Module } from '@nestjs/common';
import { GATEWAY_URL, GatewayClient } from './gateway.client.js';
import { StorefrontController } from './storefront.controller.js';

@Module({
  controllers: [StorefrontController],
  providers: [
    GatewayClient,
    { provide: GATEWAY_URL, useFactory: () => process.env.GATEWAY_URL ?? 'http://localhost:8080' },
  ],
})
export class AppModule {}
