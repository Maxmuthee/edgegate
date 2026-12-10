import 'reflect-metadata';
import { NestFactory } from '@nestjs/core';
import { AppModule } from './app.module.js';

const app = await NestFactory.create(AppModule);
app.enableShutdownHooks();
const port = Number(process.env.PORT ?? 4000);
await app.listen(port);
console.log(`bff listening on :${port}, gateway ${process.env.GATEWAY_URL ?? 'http://localhost:8080'}`);
