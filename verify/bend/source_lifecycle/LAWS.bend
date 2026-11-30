import Base
import ./MODEL.bend as M

law review_iff_pending:
  for +src: M.Src
  for +f: M.Facts
  {M.is_review(M.refresh_src(f, src)) == M.fact_pend(f) : Bool}

law refresh_settles:
  for +src: M.Src
  for +f: M.Facts
  {M.is_settled(M.refresh_src(f, src)) == True{} : Bool}

law accepted_settles:
  for +src: M.Src
  for +f: M.Facts
  {Bool.or(Bool.not(M.fact_acc(f)), Bool.or(M.fact_pend(f), M.is_done(M.refresh_src(f, src)))) == True{} : Bool}

law failed_sticky_settled:
  for +src: M.Src
  for +f: M.Facts
  {Bool.or(Bool.not(M.is_fail(src)), Bool.or(M.fact_pend(f), Bool.or(M.fact_rej(f), Bool.or(M.fact_acc(f), M.is_fail(M.refresh_src(f, src)))))) == True{} : Bool}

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

law failed_source_turns_ignored_when_rejected:
  {M.refresh_src(M.Facts{False{}, False{}, True{}}, M.SFail{}) == M.SIgnore{} : M.Src}

law failed_source_turns_review_when_pending:
  {M.refresh_src(M.Facts{True{}, False{}, False{}}, M.SFail{}) == M.SReview{} : M.Src}

law extracted_document_can_hide_ignored_source:
  {Bool.and(M.is_extracted(M.refresh_doc(M.Facts{False{}, False{}, True{}}, M.DReview{})), M.is_ignore(M.refresh_src(M.Facts{False{}, False{}, True{}}, M.SReview{}))) == True{} : Bool}

law accepted_wins_over_rejected:
  {M.refresh_src(M.Facts{False{}, True{}, True{}}, M.SFail{}) == M.SDone{} : M.Src}
