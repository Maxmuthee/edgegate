import 'reflect-metadata';
import { after, before, describe, it } from 'node:test';
import assert from 'node:assert/strict';
import http from 'node:http';
import type { AddressInfo } from 'node:net';
import type { INestApplication } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import request from 'supertest';
import { AppModule } from './app.module.js';
import { GATEWAY_URL } from './gateway.client.js';

const ORDER = '0b1136f5-0000-4000-8000-000000000001';
const UNPAID = '60a7a861-0000-4000-8000-000000000002';

/** Stands in for edgegate: canned orderflow answers, and a record of what was asked. */
const seen: { path: string; auth?: string }[] = [];
const fakeGateway = http.createServer((req, res) => {
  seen.push({ path: req.url!, auth: req.headers.authorization });
  const json = (status: number, body: unknown) => {
    res.writeHead(status, { 'content-type': 'application/json' });
    res.end(JSON.stringify(body));
  };
  const signedIn = req.headers.authorization === 'Bearer amina';
  if (req.url!.startsWith('/api/products')) {
    return json(200, { content: [
      { id: 'k', sku: 'KTL-ELEC-17', name: 'Electric kettle 1.7 L', priceCents: 349900, currency: 'KES', stock: 120 },
      { id: 'j', sku: 'JKO-2BURNER', name: 'Two-burner gas cooker', priceCents: 899900, currency: 'KES', stock: 0 },
    ] });
  }
  if (!signedIn) return json(401, { title: 'Unauthorized', status: 401 });
  if (req.url === '/api/orders?limit=3') {
    return json(200, { items: [{ id: ORDER, status: 'PAID', totalCents: 509700, itemCount: 2, createdAt: 'x' }] });
  }
  if (req.url === `/api/orders/${ORDER}` || req.url === `/api/orders/${UNPAID}`) {
    return json(200, { id: req.url.split('/').pop(), status: 'PAID', totalCents: 509700, currency: 'KES', items: [], createdAt: 'x' });
  }
  if (req.url === `/api/payments/order/${ORDER}`) {
    return json(200, { status: 'SUCCEEDED', failureReason: null, updatedAt: 'y' });
  }
  if (req.url === `/api/receipts/${ORDER}`) {
    return json(200, { number: 'R-001001', status: 'PAID', total: 'KES 5,097.00', lines: [] });
  }
  if (req.url === '/api/notifications') {
    return json(200, [
      { orderId: ORDER, channel: 'EMAIL', message: 'Payment of KES 5,097.00 received', createdAt: 'z' },
      { orderId: 'other', channel: 'EMAIL', message: 'not about this order', createdAt: 'z' },
    ]);
  }
  json(404, {});
});

let app: INestApplication;

before(async () => {
  await new Promise<void>((r) => fakeGateway.listen(0, '127.0.0.1', r));
  const { port } = fakeGateway.address() as AddressInfo;
  const moduleRef = await Test.createTestingModule({ imports: [AppModule] })
    .overrideProvider(GATEWAY_URL).useValue(`http://127.0.0.1:${port}`)
    .compile();
  app = moduleRef.createNestApplication({ logger: false });
  await app.init();
});

after(async () => {
  await app.close();
  fakeGateway.close();
});

describe('GET /bff/storefront', () => {
  it('shows the catalog to anyone, formatted for the screen', async () => {
    const res = await request(app.getHttpServer()).get('/bff/storefront').expect(200);
    assert.deepEqual(res.body.products[0], { id: 'k', name: 'Electric kettle 1.7 L', price: 'KES 3,499.00', inStock: true });
    assert.equal(res.body.products[1].inStock, false);
    assert.equal(res.body.recentOrders, null);
  });

  it('adds recent orders for a signed-in shopper and forwards her token', async () => {
    seen.length = 0;
    const res = await request(app.getHttpServer()).get('/bff/storefront').set('authorization', 'Bearer amina').expect(200);
    assert.deepEqual(res.body.recentOrders, [{ id: ORDER, status: 'PAID', total: 'KES 5,097.00', items: 2 }]);
    assert.ok(seen.some((s) => s.path === '/api/orders?limit=3' && s.auth === 'Bearer amina'));
  });
});

describe('GET /bff/orders/:id', () => {
  it('merges the order, its payment, its receipt and only its own messages', async () => {
    const res = await request(app.getHttpServer()).get(`/bff/orders/${ORDER}`).set('authorization', 'Bearer amina').expect(200);
    assert.equal(res.body.total, 'KES 5,097.00');
    assert.deepEqual(res.body.payment, { status: 'SUCCEEDED', reason: null, at: 'y' });
    assert.deepEqual(res.body.messages, ['Payment of KES 5,097.00 received']);
    assert.deepEqual(res.body.receipt, { number: 'R-001001', status: 'PAID', total: 'KES 5,097.00' });
  });

  it('shows payment as pending while payments has nothing yet', async () => {
    const res = await request(app.getHttpServer()).get(`/bff/orders/${UNPAID}`).set('authorization', 'Bearer amina').expect(200);
    assert.equal(res.body.payment, null);
    assert.equal(res.body.receipt, null);
  });

  it('passes 401 through and rejects bad ids before calling anything', async () => {
    await request(app.getHttpServer()).get(`/bff/orders/${ORDER}`).expect(401);
    seen.length = 0;
    await request(app.getHttpServer()).get('/bff/orders/not-a-uuid').set('authorization', 'Bearer amina').expect(400);
    assert.equal(seen.length, 0);
  });

  it('returns 404 for an order that does not exist', async () => {
    await request(app.getHttpServer())
      .get('/bff/orders/99999999-0000-4000-8000-000000000009').set('authorization', 'Bearer amina').expect(404);
  });
});
