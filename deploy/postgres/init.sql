-- one Postgres server, one database per service: no service reads another's tables
create database auth;
create database orders;
create database payments;
create database receipts;
