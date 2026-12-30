-- Upgrade the disabled automatic-tagging defaults created for selected Candy subjects.
UPDATE knowledge_bases
SET auto_tag_config = json_set(auto_tag_config, '$.enabled', json('true'))
WHERE deleted_at IS NULL
  AND json_extract(auto_tag_config, '$.enabled') = 0
  AND json_extract(auto_tag_config, '$.school_subjects_only') = 1
  AND json_extract(auto_tag_config, '$.max_tags') = 1
  AND EXISTS (
      SELECT 1 FROM candy_provisionings AS binding
      WHERE binding.knowledge_base_id = knowledge_bases.id
        AND binding.tenant_id = knowledge_bases.tenant_id
  );
