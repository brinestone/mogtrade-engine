create type oauth_providers as enum('google', 'facebook', 'apple', 'telegram');

create table
    oauth_verifications (
        id varchar(16) primary key,
        provider oauth_providers not null,
        created_at timestamptz not null default now(),
        updated_at timestamptz not null default now(),
        valid_until interval default '5 minutes'::interval,
        redirect_url text,
        used_at timestamptz
    );

create index "oauth_verifications_created_at" on "oauth_verifications" ("created_at");

create index "oauth_verifications_provider" on "oauth_verifications" ("provider");

create view
    vw_oauth_verifications as
select
    o.*,
    (o.created_at + o.valid_until)::timestamptz as expires_at,
    ((o.created_at + o.valid_until) <= now())::boolean as expired,
    (o.used_at is not null)::boolean as used
from
    oauth_verifications o
order by
    created_at desc;