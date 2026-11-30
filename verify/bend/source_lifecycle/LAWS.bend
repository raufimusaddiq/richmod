import Base
import ./MODEL.bend as M

law review_iff_pending:
  for +src: M.Src
  for +f: M.Facts
  {M.is_review(M.refresh_src(f, src)) == Bool.and(M.fact_pend(f), Bool.or(Bool.not(M.is_fail(src)), M.fact_acc(f))) : Bool}

law refresh_settles:
  for +src: M.Src
  for +f: M.Facts
  {M.is_settled(M.refresh_src(f, src)) == True{} : Bool}

law accepted_settles:
  for +src: M.Src
  for +f: M.Facts
  {Bool.or(Bool.not(M.fact_acc(f)), Bool.or(M.fact_pend(f), M.is_done(M.refresh_src(f, src)))) == True{} : Bool}

law failed_sticky:
  for +src: M.Src
  for +f: M.Facts
  {Bool.or(Bool.not(M.is_fail(src)), Bool.or(M.fact_acc(f), M.is_fail(M.refresh_src(f, src)))) == True{} : Bool}

law ignored_sticky_settled:
  for +src: M.Src
  for +f: M.Facts
  {Bool.or(Bool.not(M.is_ignore(src)), Bool.or(M.fact_acc(f), Bool.or(M.fact_pend(f), M.is_ignore(M.refresh_src(f, src))))) == True{} : Bool}

law source_refresh_idempotent:
  for +src: M.Src
  for +f: M.Facts
  {M.src_same(M.refresh_src(f, M.refresh_src(f, src)), M.refresh_src(f, src)) == True{} : Bool}

law document_refresh_idempotent:
  for +doc: M.Doc
  for +f: M.Facts
  {M.doc_same(M.refresh_doc(f, M.refresh_doc(f, doc)), M.refresh_doc(f, doc)) == True{} : Bool}

law document_extracted_iff_filtered_and_open:
  for +doc: M.Doc
  for +f: M.Facts
  {M.is_extracted(M.refresh_doc(f, doc)) == Bool.and(M.in_doc_filter(doc), Bool.not(M.fact_pend(f))) : Bool}

law extracted_document_is_not_review_source:
  for +src: M.Src
  for +doc: M.Doc
  for +f: M.Facts
  {Bool.or(Bool.not(M.is_extracted(M.refresh_doc(f, doc))), Bool.not(M.is_review(M.refresh_src(f, src)))) == True{} : Bool}

law ignored_source_not_review_document:
  for +src: M.Src
  for +doc: M.Doc
  for +f: M.Facts
  {Bool.or(Bool.not(M.is_ignore(M.refresh_src(f, src))), Bool.not(M.doc_is_review(M.refresh_doc(f, doc)))) == True{} : Bool}

law fail_event_requires_no_facts:
  for +f: M.Facts
  {M.event_allowed(M.EvFail{}, f) == M.is_blank_facts(f) : Bool}

law failed_stays_under_auto_events:
  for +e: M.Ev
  for +l: M.Life
  {Bool.or(Bool.not(M.life_is_fail(l)), Bool.or(M.is_explicit_ignore(e), Bool.or(M.adds_accept(e), Bool.or(M.fact_acc(M.life_facts(l)), M.life_is_fail(M.step(e, l)))))) == True{} : Bool}

law queue_drained_settles:
  for +l: M.Life
  {M.is_settled(M.life_src(M.step(M.EvQueueDrained{}, l))) == True{} : Bool}

law album_ignores_at_limit:
  for +a: M.Album
  {M.page_ignored(M.album_add(a)) == M.album_at_limit(a) : Bool}

law album_under_limit_is_added:
  for +a: M.Album
  {Bool.or(M.album_at_limit(a), Bool.not(M.page_ignored(M.album_add(a)))) == True{} : Bool}

law album_ignored_never_records:
  for +a: M.Album
  {Bool.or(Bool.not(M.page_ignored(M.album_add(a))), Bool.not(M.page_creates_transaction(M.album_add(a)))) == True{} : Bool}

law failed_source_stays_failed_when_rejected:
  {M.refresh_src(M.Facts{False{}, False{}, True{}}, M.SFail{}) == M.SFail{} : M.Src}

law failed_source_stays_failed_when_pending:
  {M.refresh_src(M.Facts{True{}, False{}, False{}}, M.SFail{}) == M.SFail{} : M.Src}

law failed_source_revives_on_accepted:
  {M.refresh_src(M.Facts{False{}, True{}, False{}}, M.SFail{}) == M.SDone{} : M.Src}

law ignored_source_may_keep_extracted_document:
  {Bool.and(M.is_extracted(M.refresh_doc(M.Facts{False{}, False{}, True{}}, M.DReview{})), M.is_ignore(M.refresh_src(M.Facts{False{}, False{}, True{}}, M.SReview{}))) == True{} : Bool}

law accepted_wins_over_rejected:
  {M.refresh_src(M.Facts{False{}, True{}, True{}}, M.SFail{}) == M.SDone{} : M.Src}
