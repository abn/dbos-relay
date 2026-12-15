-- Restore the original application name check constraint <=255.
-- Rebuild the table to change the constraint.
-- If any row has a 256-character name, the INSERT will fail with a
-- constraint violation, preserving data integrity.

CREATE TABLE applications_backup AS SELECT * FROM applications;
CREATE TABLE executors_backup AS SELECT * FROM executors;
CREATE TABLE alerting_rules_backup AS SELECT * FROM alerting_rules;
CREATE TABLE recovery_dispatches_backup AS SELECT * FROM recovery_dispatches;
CREATE TABLE autoscaling_policies_backup AS SELECT * FROM autoscaling_policies;

CREATE TABLE applications_new (
    id               text PRIMARY KEY,
    organisation_id  text NOT NULL REFERENCES organisations(id) ON DELETE CASCADE,
    name             text NOT NULL
                     CHECK (length(name) >= 3 AND length(name) <= 255),
    settings         text NOT NULL DEFAULT '{}',
    created_at       text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (organisation_id, name)
);

INSERT INTO applications_new (id, organisation_id, name, settings, created_at)
    SELECT id, organisation_id, name, settings, created_at FROM applications_backup;

DROP TABLE applications;

ALTER TABLE applications_new RENAME TO applications;

DROP TABLE executors;

CREATE TABLE executors (
    id                   text PRIMARY KEY,
    application_id       text NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    executor_id          text NOT NULL,
    application_version  text NOT NULL DEFAULT '',
    hostname             text NOT NULL DEFAULT '',
    metadata             text NOT NULL DEFAULT '{}',
    status               text NOT NULL DEFAULT 'connected'
                         CHECK (status IN ('connected', 'disconnected', 'dead')),
    owner_instance_id    text REFERENCES instances(id) ON DELETE SET NULL,
    lease_expires_at     text,
    connected_at         text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    last_seen_at         text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    disconnected_at      text,
    UNIQUE (application_id, executor_id)
);

INSERT INTO executors (id, application_id, executor_id, application_version, hostname, metadata, status, owner_instance_id, lease_expires_at, connected_at, last_seen_at, disconnected_at)
    SELECT id, application_id, executor_id, application_version, hostname, metadata, status, owner_instance_id, lease_expires_at, connected_at, last_seen_at, disconnected_at FROM executors_backup;

CREATE INDEX executors_status_lease_idx ON executors (status, lease_expires_at);
CREATE INDEX executors_status_disconnected_idx ON executors (status, disconnected_at);
CREATE INDEX executors_owner_idx ON executors (owner_instance_id);

DROP TABLE alerting_rules;

CREATE TABLE alerting_rules (
    id                       text PRIMARY KEY,
    application_id           text NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    receiving_application_id text NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    rule_type                text NOT NULL CHECK (rule_type IN ('WorkflowFailure', 'SlowQueue', 'UnresponsiveApplication', 'RecoveryFlapping', 'StrandedVersion')),
    rule_metadata            text NOT NULL DEFAULT '{}',
    min_interval_secs        integer,
    last_fired_at            text,
    created_at               text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

INSERT INTO alerting_rules (id, application_id, receiving_application_id, rule_type, rule_metadata, min_interval_secs, last_fired_at, created_at)
    SELECT id, application_id, receiving_application_id, rule_type, rule_metadata, min_interval_secs, last_fired_at, created_at FROM alerting_rules_backup;

CREATE INDEX alerting_rules_app_idx ON alerting_rules (application_id);
CREATE INDEX alerting_rules_receiving_app_idx ON alerting_rules (receiving_application_id);

DROP TABLE recovery_dispatches;

CREATE TABLE recovery_dispatches (
    id                 text PRIMARY KEY,
    application_id     text NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    dead_executor_id   text NOT NULL,
    target_executor_id text NOT NULL,
    dispatched_at      text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    success            integer NOT NULL DEFAULT 1
);

INSERT INTO recovery_dispatches (id, application_id, dead_executor_id, target_executor_id, dispatched_at, success)
    SELECT id, application_id, dead_executor_id, target_executor_id, dispatched_at, success FROM recovery_dispatches_backup;

CREATE INDEX recovery_dispatches_app_dead_idx ON recovery_dispatches (application_id, dead_executor_id, dispatched_at);

DROP TABLE autoscaling_policies;

CREATE TABLE autoscaling_policies (
    application_id           text PRIMARY KEY REFERENCES applications(id) ON DELETE CASCADE,
    queue                    text NOT NULL,
    max_old_versions         integer,
    max_executors_old        integer,
    created_at               text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at               text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

INSERT INTO autoscaling_policies (application_id, queue, max_old_versions, max_executors_old, created_at, updated_at)
    SELECT application_id, queue, max_old_versions, max_executors_old, created_at, updated_at FROM autoscaling_policies_backup;

DROP TABLE applications_backup;
DROP TABLE executors_backup;
DROP TABLE alerting_rules_backup;
DROP TABLE recovery_dispatches_backup;
DROP TABLE autoscaling_policies_backup;
