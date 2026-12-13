import { useEffect, useRef, useState } from "react";
import { PublicFooter, PublicNav } from "./PublicShell";
import LandingDemo, { LandingTour, SampleDashboard } from "./LandingDemo.js";
import LandingBook from "./LandingBook.js";
import { usePrefersReducedMotion } from "../lib/useMotion.js";

export default function LandingPage() {
  const sceneRef = useRef(null);
  const sample = useRef(null);
  const [entries, setEntries] = useState([]);
  const [selected, setSelected] = useState("home");
  const openSample = id => {
    setSelected(id);
    sample.current.showModal();
    sample.current.scrollTop = 0;
  };
  const reduced = usePrefersReducedMotion();

  useEffect(() => {
    if (reduced) return undefined;
    const root = sceneRef.current;
    if (!root) return undefined;
    const targets = root.querySelectorAll(".landing-beat h2, .landing-beat p, .landing-sample, .landing-light, .landing-skip, .landing-tour h2, .landing-tour > p, .landing-tour-copy, .landing-modes, .landing-demo-frame");
    const reveal = new IntersectionObserver(entries => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue;
        entry.target.classList.add("unfold");
        reveal.unobserve(entry.target);
      }
    }, { threshold: .12 });
    targets.forEach(target => reveal.observe(target));
    return () => reveal.disconnect();
  }, [reduced]);

  return <main className="public-shell landing-shell">
    <PublicNav />
    <div className="public-content landing-content" ref={sceneRef}>
      <div className="landing-scene" data-scene="ledger">
        <LandingBook sceneRef={sceneRef} />
        <LandingDemo sceneRef={sceneRef} openSample={() => openSample("home")} />
      </div>

      <LandingTour openSample={openSample} entries={entries} setEntries={setEntries}/>
      <dialog className="sample-dialog" ref={sample} aria-label="Dasbor contoh keluarga Putra">
        <SampleDashboard close={() => sample.current.close()} active={selected} setActive={setSelected} entries={entries} setEntries={setEntries}/>
      </dialog>

      <PublicFooter />
    </div>
  </main>;
}
