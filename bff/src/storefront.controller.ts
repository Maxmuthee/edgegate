import { Controller, Get, Headers, NotFoundException, Param, ParseUUIDPipe } from '@nestjs/common';
import { GatewayClient } from './gateway.client.js';

interface Product { id: string; sku: string; name: string; priceCents: number; currency: string; stock: number }
interface ProductPage { content: Product[] }
interface OrderSummary { id: string; status: string; totalCents: number; itemCount: number; createdAt: string }
interface OrderList { items: OrderSummary[] }
interface Order { id: string; status: string; totalCents: number; currency: string; items: unknown[]; createdAt: string }
interface Payment { status: string; failureReason: string | null; updatedAt: string }
interface Notification { orderId: string; channel: string; message: string; createdAt: string }
interface Receipt { number: string; status: string; total: string }

/**
 * One request per screen. A phone on a slow network pays for round trips, so the BFF
 * makes the calls in parallel next to the services and returns exactly what the screen shows.
 */
@Controller('bff')
export class StorefrontController {
  constructor(private readonly gateway: GatewayClient) {}

  /** Home screen: the catalog, plus the shopper's last three orders when signed in. */
  @Get('storefront')
  async storefront(@Headers('authorization') authorization?: string) {
    const [catalog, orders] = await Promise.all([
      this.gateway.get<ProductPage>('/api/products?size=8'),
      authorization ? this.gateway.get<OrderList>('/api/orders?limit=3', authorization) : Promise.resolve(null),
    ]);
    return {
      products: (catalog?.content ?? []).map((p) => ({
        id: p.id, name: p.name, price: money(p.currency, p.priceCents), inStock: p.stock > 0,
      })),
      recentOrders: orders?.items.map((o) => ({
        id: o.id, status: o.status, total: money('KES', o.totalCents), items: o.itemCount,
      })) ?? null,
    };
  }

  /** Order screen: the order, its payment, its receipt and the messages about it, from three services. */
  @Get('orders/:id')
  async order(@Param('id', new ParseUUIDPipe()) id: string, @Headers('authorization') authorization?: string) {
    const [order, payment, notifications, receipt] = await Promise.all([
      this.gateway.get<Order>(`/api/orders/${id}`, authorization),
      this.gateway.get<Payment>(`/api/payments/order/${id}`, authorization),
      this.gateway.get<Notification[]>('/api/notifications', authorization),
      this.gateway.get<Receipt>(`/api/receipts/${id}`, authorization),
    ]);
    if (!order) throw new NotFoundException('Order not found');
    return {
      id: order.id,
      status: order.status,
      total: money(order.currency, order.totalCents),
      items: order.items,
      placedAt: order.createdAt,
      // a 404 from payments just means it has not been processed yet
      payment: payment ? { status: payment.status, reason: payment.failureReason, at: payment.updatedAt } : null,
      messages: (notifications ?? []).filter((n) => n.orderId === id).map((n) => n.message),
      // from the .NET service; null until the payment has gone through
      receipt: receipt ? { number: receipt.number, status: receipt.status, total: receipt.total } : null,
    };
  }
}

export function money(currency: string, cents: number): string {
  return `${currency} ${(cents / 100).toLocaleString('en-KE', { minimumFractionDigits: 2 })}`;
}
