import { HttpException, HttpStatus, Inject, Injectable } from '@nestjs/common';

export const GATEWAY_URL = Symbol('GATEWAY_URL');

/** Calls orderflow through edgegate, passing the caller's token along unchanged. */
@Injectable()
export class GatewayClient {
  constructor(@Inject(GATEWAY_URL) private readonly baseUrl: string) {}

  /** Returns the parsed body, or null on 404 (callers decide whether that is an error). */
  async get<T>(path: string, authorization?: string): Promise<T | null> {
    let res: Response;
    try {
      res = await fetch(this.baseUrl + path, {
        headers: authorization ? { authorization } : {},
        signal: AbortSignal.timeout(5000),
      });
    } catch {
      throw new HttpException('The gateway is not responding', HttpStatus.BAD_GATEWAY);
    }
    if (res.status === 404) return null;
    if (res.status === 401 || res.status === 403 || res.status === 429) {
      // the caller's problem, not ours: pass it through as-is
      throw new HttpException(await res.json().catch(() => ({})), res.status);
    }
    if (!res.ok) {
      throw new HttpException(`Upstream ${path} answered ${res.status}`, HttpStatus.BAD_GATEWAY);
    }
    return (await res.json()) as T;
  }
}
