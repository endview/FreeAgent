-- Schema 3. Keep schema 1/2 sources unchanged: their hashes identify old backups.
-- Retain physical column positions so pg_dump and pg_restore produce the same catalog.
ALTER TABLE fa.runs RENAME TO run_rows;
ALTER TABLE fa.attempts RENAME TO attempt_rows;
ALTER TABLE fa.run_rows ALTER COLUMN config_doc DROP EXPRESSION;
ALTER TABLE fa.attempt_rows ALTER COLUMN request_doc DROP EXPRESSION,
                           ALTER COLUMN response_doc DROP EXPRESSION;

-- No generated document on a hot row. The lifecycle BEFORE UPDATE trigger must
-- remain in force even on progress, timing and attempt-sequence updates.
CREATE FUNCTION fa.run_projection(d jsonb) RETURNS jsonb LANGUAGE sql IMMUTABLE STRICT AS $$
 SELECT jsonb_strip_nulls(jsonb_build_object(
   'Permission',jsonb_build_object('mode',d#>'{Permission,mode}','entry',d#>'{Permission,entry}',
                                   'person_id',d#>'{Permission,person_id}'),
   'analysis_source',jsonb_build_object('digest',d#>'{analysis_source,digest}'),
   'Channel',jsonb_build_object('access_revision',d#>'{Channel,access_revision}')))
   || CASE WHEN d ? 'extension_trigger'
       THEN jsonb_build_object('extension_trigger',jsonb_build_object('kind',d#>'{extension_trigger,kind}'))
       ELSE '{}'::jsonb END
$$;

CREATE FUNCTION fa.request_projection(d jsonb) RETURNS jsonb LANGUAGE sql IMMUTABLE STRICT AS $$
 SELECT jsonb_strip_nulls(jsonb_build_object(
   'Name',d->'Name','ID',d->'ID','Purpose',d->'Purpose','SupplementalKey',d->'SupplementalKey',
   'MaxOutputTokens',d->'MaxOutputTokens',
   'Arguments',jsonb_build_object('background',d#>'{Arguments,background}','mode',d#>'{Arguments,mode}')))
$$;

CREATE FUNCTION fa.response_projection(d jsonb) RETURNS jsonb LANGUAGE sql IMMUTABLE STRICT AS $$
 SELECT jsonb_strip_nulls(jsonb_build_object(
   'IsError',d->'IsError','Outcome',jsonb_build_object('status',d#>'{Outcome,status}'),
   'Failure',CASE WHEN d->'Failure'!='null'::jsonb THEN true END,
   'Receipts',CASE WHEN d#>'{Receipts,0}' IS NOT NULL THEN jsonb_build_array(jsonb_build_object(
      'kind',d#>'{Receipts,0,kind}','status',d#>'{Receipts,0,status}','command_id',d#>'{Receipts,0,command_id}')) END))
   || CASE WHEN d ? 'Usage' THEN jsonb_build_object('Usage',
         jsonb_strip_nulls(jsonb_build_object('output_tokens',d#>'{Usage,output_tokens}')))
      ELSE '{}'::jsonb END
$$;

-- Compact, ordered references. A separately verified whole-payload digest
-- detects missing, substituted and reordered chunks during reconstruction.
CREATE TABLE fa.evidence_chunks (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 digest bytea NOT NULL UNIQUE,
 body text NOT NULL,
 CHECK (sha256(convert_to(body,'UTF8'))=digest)
);
CREATE TRIGGER a_owner_fence BEFORE INSERT OR UPDATE OR DELETE ON fa.evidence_chunks
 FOR EACH STATEMENT EXECUTE FUNCTION fa.fence_writer();

ALTER TABLE fa.run_rows ADD COLUMN config_parts bigint[];
ALTER TABLE fa.attempt_rows ADD COLUMN request_parts bigint[];

-- JSON (not jsonb) preserves each original token. Literal U+0001 cannot occur
-- in valid JSON. Only split compact arrays emitted by the encoder. In particular
-- a user string containing escaped JSON cannot inject a part reference.
CREATE FUNCTION fa.evidence_segments(raw text) RETURNS text[]
LANGUAGE plpgsql IMMUTABLE STRICT AS $$
DECLARE
 doc json := raw::json;
 field text;
 block json;
 pieces text;
 marked text := raw;
 sep text := chr(1);
BEGIN
 FOREACH field IN ARRAY ARRAY['Tools','Messages'] LOOP
   block := doc->field;
   IF json_typeof(block) IS DISTINCT FROM 'array' OR json_array_length(block)=0 THEN CONTINUE; END IF;
   SELECT string_agg(elem::text,sep||','||sep ORDER BY ord) INTO pieces
   FROM json_array_elements(block) WITH ORDINALITY AS t(elem,ord);
   marked := replace(marked, '"'||field||'":'||block::text,
                    '"'||field||'":['||sep||pieces||sep||']');
 END LOOP;
 IF replace(marked,sep,'') COLLATE "C" <> raw COLLATE "C" THEN
   RETURN ARRAY[raw];
 END IF;
 RETURN string_to_array(marked,sep);
END $$;

CREATE FUNCTION fa.pack_evidence(raw text) RETURNS bigint[]
LANGUAGE plpgsql VOLATILE STRICT AS $$
DECLARE
 parts text[] := fa.evidence_segments(raw);
 ids bigint[];
BEGIN
 -- Insert in digest order, then lock in ID order against simultaneous purges.
 -- A purge can retire the last reference between these two statements.
 FOR pass IN 1..2 LOOP
 INSERT INTO fa.evidence_chunks(digest,body)
 SELECT DISTINCT ON (h) h,body
 FROM (SELECT sha256(convert_to(x,'UTF8')) AS h,x AS body FROM unnest(parts) x) p
 WHERE NOT EXISTS (SELECT 1 FROM fa.evidence_chunks c WHERE c.digest=p.h)
 ORDER BY h ON CONFLICT(digest) DO NOTHING;
 SELECT array_agg(id ORDER BY ord) INTO ids FROM (
   SELECT c.id,p.ord FROM unnest(parts) WITH ORDINALITY p(body,ord)
   JOIN fa.evidence_chunks c ON c.digest=sha256(convert_to(p.body,'UTF8'))
                           AND c.body COLLATE "C"=p.body COLLATE "C"
   ORDER BY c.id FOR KEY SHARE OF c
 ) locked;
   IF cardinality(ids)=cardinality(parts) THEN RETURN ids; END IF;
 END LOOP;
 RAISE EXCEPTION 'evidence chunk missing or conflicting' USING ERRCODE='22000';
END $$;

CREATE FUNCTION fa.expand_evidence(raw text, ids bigint[]) RETURNS text
LANGUAGE plpgsql STABLE AS $$
DECLARE
 result text;
 n bigint;
BEGIN
 IF ids IS NULL THEN RETURN raw; END IF;
 SELECT string_agg(c.body,'' ORDER BY p.ord),count(*) INTO result,n
 FROM unnest(ids) WITH ORDINALITY p(id,ord) JOIN fa.evidence_chunks c USING(id);
 IF n<>cardinality(ids) OR result IS NULL OR encode(sha256(convert_to(result,'UTF8')),'hex')<>raw THEN
   RAISE EXCEPTION 'invalid evidence reference' USING ERRCODE='22000';
 END IF;
 RETURN result;
END $$;

CREATE FUNCTION fa.store_run_payload() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 NEW.config_doc := fa.run_projection(NEW.config_json::jsonb);
 NEW.config_parts := fa.pack_evidence(NEW.config_json);
 NEW.config_json := encode(sha256(convert_to(NEW.config_json,'UTF8')),'hex');
 RETURN NEW;
END $$;

CREATE FUNCTION fa.store_attempt_payload() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 NEW.request_doc := fa.request_projection(NEW.request_json::jsonb);
 IF NEW.kind='model' THEN
   NEW.request_parts := fa.pack_evidence(NEW.request_json);
   NEW.request_json := encode(sha256(convert_to(NEW.request_json,'UTF8')),'hex');
 ELSE
   NEW.request_parts := NULL;
 END IF;
 RETURN NEW;
END $$;
CREATE FUNCTION fa.store_attempt_result() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 NEW.response_doc := fa.response_projection(fa.response_document(NEW.response_json));
 RETURN NEW;
END $$;

CREATE TRIGGER z_pack_run BEFORE INSERT OR UPDATE OF config_json ON fa.run_rows
 FOR EACH ROW EXECUTE FUNCTION fa.store_run_payload();
CREATE TRIGGER z_pack_attempt BEFORE INSERT OR UPDATE OF request_json ON fa.attempt_rows
 FOR EACH ROW EXECUTE FUNCTION fa.store_attempt_payload();
CREATE TRIGGER z_pack_result BEFORE INSERT OR UPDATE OF response_json ON fa.attempt_rows
 FOR EACH ROW EXECUTE FUNCTION fa.store_attempt_result();

-- Migration runs under the exclusive offline lock. Trashed conversations
-- must be rewritten too. The guard is restored before this transaction commits.
ALTER TABLE fa.run_rows DISABLE TRIGGER a_lifecycle;
ALTER TABLE fa.run_rows DISABLE TRIGGER z_maintenance_revision;
ALTER TABLE fa.attempt_rows DISABLE TRIGGER z_maintenance_revision;
UPDATE fa.run_rows SET config_json=config_json;
UPDATE fa.attempt_rows SET request_json=request_json,response_json=response_json;
ALTER TABLE fa.run_rows ENABLE TRIGGER a_lifecycle;
ALTER TABLE fa.run_rows ENABLE TRIGGER z_maintenance_revision;
ALTER TABLE fa.attempt_rows ENABLE TRIGGER z_maintenance_revision;
CREATE INDEX run_chunk_usage ON fa.run_rows USING gin(config_parts);
CREATE INDEX attempt_chunk_usage ON fa.attempt_rows USING gin(request_parts) WHERE request_parts IS NOT NULL;

-- Only unreferenced evidence may be retired. Serialize with pack_evidence
-- before checking both indexes, including protected attempts left after purge.
CREATE FUNCTION fa.free_evidence() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 ids bigint[];
 retained bigint[];
BEGIN
 IF TG_TABLE_NAME='run_rows' THEN ids:=OLD.config_parts; ELSE ids:=OLD.request_parts; END IF;
 IF ids IS NULL THEN RETURN NULL; END IF;
 IF TG_OP='UPDATE' THEN
   IF TG_TABLE_NAME='run_rows' THEN retained:=NEW.config_parts; ELSE retained:=NEW.request_parts; END IF;
   -- Do not upgrade the shared locks taken by our own replacement to
   -- exclusive locks on unchanged tools used by other conversations.
   ids:=ARRAY(SELECT unnest(ids) EXCEPT SELECT unnest(retained));
   IF cardinality(ids)=0 THEN RETURN NULL; END IF;
 END IF;
 PERFORM id FROM fa.evidence_chunks WHERE id=ANY(ids) ORDER BY id FOR UPDATE;
 DELETE FROM fa.evidence_chunks c WHERE c.id=ANY(ids)
   AND NOT EXISTS (SELECT 1 FROM fa.run_rows WHERE config_parts @> ARRAY[c.id])
   AND NOT EXISTS (SELECT 1 FROM fa.attempt_rows WHERE request_parts @> ARRAY[c.id]);
 RETURN NULL;
END $$;

CREATE TRIGGER free_run_chunks AFTER DELETE OR UPDATE OF config_json ON fa.run_rows
 FOR EACH ROW EXECUTE FUNCTION fa.free_evidence();
CREATE TRIGGER free_attempt_chunks AFTER DELETE OR UPDATE OF request_json ON fa.attempt_rows
 FOR EACH ROW EXECUTE FUNCTION fa.free_evidence();

-- SQL callers read the original exact bytes. Updates to ordinary columns,
-- row locks, ordering and deletes pass through to the guarded base tables.
CREATE VIEW fa.runs AS SELECT id,conversation_id,request_key,prompt,
 fa.expand_evidence(config_json,config_parts) AS config_json,config_doc,
 status,stop_reason,steps,elapsed_ms,output,created_at,updated_at,active_since,seq,last_attempt_seq
 FROM fa.run_rows;
CREATE VIEW fa.attempts AS SELECT id,run_id,kind,call_id,status,
 fa.expand_evidence(request_json,request_parts) AS request_json,request_doc,
 response_json,response_doc,seq FROM fa.attempt_rows;
