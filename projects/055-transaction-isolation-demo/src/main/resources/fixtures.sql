TRUNCATE isolation_lab.accounts, isolation_lab.doctors, isolation_lab.rooms,
         isolation_lab.bookings, isolation_lab.guarded_bookings RESTART IDENTITY;

INSERT INTO isolation_lab.accounts (id, owner, balance) VALUES (1, 'Alice', 100);
INSERT INTO isolation_lab.doctors (name, on_call) VALUES ('Ada', true), ('Ben', true);
INSERT INTO isolation_lab.rooms (id, name) VALUES (1, 'Boardroom');
