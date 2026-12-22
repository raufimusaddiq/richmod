import { useEffect, useId, useLayoutEffect, useRef, useState } from "react";

export default function ListPreview({ items = [], label = "", tail = false, showAll = false, reveal = false, children }) {
  const id = useId();
  const [expanded, setExpanded] = useState(Boolean(reveal));
  const toggleRef = useRef(null);
  const collapsedByUser = useRef(false);
  const previewCount = 2;
  const collapsible = !showAll && items.length > previewCount;
  const open = collapsible && expanded;
  const visible = showAll || !collapsible || open ? items : tail ? items.slice(-previewCount) : items.slice(0, previewCount);
  const caption = open ? "Ringkas" : `Lihat ${items.length - previewCount} lainnya`;

  useEffect(() => {
    if (!collapsible) setExpanded(false);
  }, [collapsible]);

  useEffect(() => {
    if (reveal) setExpanded(true);
  }, [reveal]);

  useLayoutEffect(() => {
    if (open || !collapsedByUser.current) return;
    collapsedByUser.current = false;
    const toggle = toggleRef.current;
    if (!toggle) return;
    toggle.focus({ preventScroll: true });
    toggle.scrollIntoView({ block: "nearest", behavior: "instant" });
  }, [open]);

  return <>
    {children(visible, id)}
    {collapsible && <button ref={toggleRef} type="button" className="list-preview-toggle" aria-controls={id} aria-expanded={open} aria-label={`${caption}, ${label}`} onClick={() => { const next = !expanded; if (!next) collapsedByUser.current = true; setExpanded(next); }}>{caption}</button>}
  </>;
}
