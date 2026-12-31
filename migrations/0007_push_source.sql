-- Push ingestion sources (docs/source-management.md P1): one API covers
-- Obsidian/Notion/CI push clients without a dedicated connector each.

alter table source_connections
  drop constraint source_connections_kind_check;

alter table source_connections
  add constraint source_connections_kind_check
  check (kind in ('github', 'confluence', 'native', 'push'));
