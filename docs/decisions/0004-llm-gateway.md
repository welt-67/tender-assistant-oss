# 0004: LLM provider and hosting
Status: proposed

Context: tender data is mostly public but vault data is company-confidential; German customers expect EU hosting and a DPA.
Decision: all LLM calls go through one gateway package; provider choice per task, EU region, zero data retention, DPA. Provider is not decided: compare candidates on the golden set (quality, cost per tender, EU residency) in week 1. Hosted users go through our gateway (metered, resale model); self-hosters bring their own key.
Consequences: provider swap is a config change; prompts and schemas are versioned.
