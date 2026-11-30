-- accord snapshot adapter for PostgreSQL.
--
-- Prints the data model of a database as the JSON `accord snapshot` reads: every
-- table and view with its columns, keys, foreign keys and comments, and for each
-- view the tables it reads.
--
-- Run it with psql against the database the project builds locally, never
-- against a real environment:
--
--   psql -X -q -v ON_ERROR_STOP=1 -f accord/adapters/postgres.sql
--   psql -X -q -v ON_ERROR_STOP=1 -v schemas=production,api -f accord/adapters/postgres.sql
--
-- Without `schemas` it takes every schema that is not PostgreSQL's own. Objects
-- that belong to an extension are left out. Descriptions come from
-- `comment on table` and `comment on column`: write them for stakeholders.

\pset format unaligned
\pset tuples_only on
\if :{?schemas}
\else
  \set schemas ''
\endif

with wanted as (
  select n.oid, n.nspname
  from pg_namespace n
  where n.nspname !~ '^pg_'
    and n.nspname <> 'information_schema'
    and (:'schemas' = '' or n.nspname = any (string_to_array(:'schemas', ',')))
),
rel as (
  select c.oid, w.nspname, c.relname, c.relkind
  from pg_class c
  join wanted w on w.oid = c.relnamespace
  where c.relkind in ('r', 'p', 'v', 'm')
    and not c.relispartition
    and not exists (
      select 1 from pg_depend d
      where d.classid = 'pg_class'::regclass and d.objid = c.oid and d.deptype = 'e'
    )
),
col as (
  select r.oid as relid,
         a.attnum,
         a.attname,
         -- The short names people use, so that a table fits in a drawing.
         replace(replace(replace(format_type(a.atttypid, a.atttypmod),
           'timestamp with time zone', 'timestamptz'),
           'timestamp without time zone', 'timestamp'),
           'character varying', 'varchar') as type,
         -- A view's columns are all nullable in the catalogue, which says nothing.
         (not a.attnotnull and r.relkind in ('r', 'p')) as nullable,
         pg_get_expr(ad.adbin, ad.adrelid) as default_value,
         col_description(r.oid, a.attnum) as description,
         exists (
           select 1 from pg_index i
           where i.indrelid = r.oid and i.indisprimary and a.attnum = any (i.indkey)
         ) as is_key,
         (
           select fn.nspname || '.' || fc.relname || '.' || fa.attname
           from pg_constraint k
           join pg_class fc on fc.oid = k.confrelid
           join pg_namespace fn on fn.oid = fc.relnamespace
           join pg_attribute fa
             on fa.attrelid = k.confrelid
            and fa.attnum = k.confkey[array_position(k.conkey, a.attnum)]
           where k.contype = 'f' and k.conrelid = r.oid and a.attnum = any (k.conkey)
           order by k.conname
           limit 1
         ) as refers_to
  from rel r
  join pg_attribute a on a.attrelid = r.oid
  left join pg_attrdef ad on ad.adrelid = a.attrelid and ad.adnum = a.attnum
  where a.attnum > 0 and not a.attisdropped
),
entity as (
  select r.nspname || '.' || r.relname as name,
         jsonb_strip_nulls(jsonb_build_object(
           'name', r.nspname || '.' || r.relname,
           'kind', case when r.relkind in ('v', 'm') then 'view' else 'table' end,
           'description', obj_description(r.oid, 'pg_class'),
           'fields', coalesce((
             select jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
               'name', c.attname,
               'type', c.type,
               'nullable', nullif(c.nullable, false),
               'key', nullif(c.is_key, false),
               'default', c.default_value,
               'references', c.refers_to,
               'description', c.description
             )) order by c.attnum)
             from col c where c.relid = r.oid
           ), '[]'::jsonb)
         )) as doc
  from rel r
),
link as (
  -- A view has to be looked at again when a table or view it reads changes.
  select distinct
         'entity:' || s.nspname || '.' || s.relname as source,
         'entity:' || r.nspname || '.' || r.relname as reader
  from rel r
  join pg_rewrite rw on rw.ev_class = r.oid
  join pg_depend d
    on d.classid = 'pg_rewrite'::regclass
   and d.objid = rw.oid
   and d.refclassid = 'pg_class'::regclass
   and d.refobjid <> r.oid
  join rel s on s.oid = d.refobjid
  where r.relkind in ('v', 'm')
)
select jsonb_pretty(jsonb_build_object(
  'entities', coalesce((select jsonb_agg(e.doc order by e.name) from entity e), '[]'::jsonb),
  'links', coalesce((
    select jsonb_agg(jsonb_build_object('when', l.source, 'recheck', l.reader, 'why', 'the view reads it') order by l.reader, l.source)
    from link l
  ), '[]'::jsonb)
));
