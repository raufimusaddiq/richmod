import Base
import ./FIXTURE.bend as F
import ./MODEL.bend as M

def p0_w1() -> M.World:
  M.step(M.fresh_world(), M.WorkerStart{})

def p0_w2() -> M.World:
  M.step(p0_w1(), M.WorkerSucceed{})

def p0() -> String:
  "P|-|S,W|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p0_w1()) ++ "|" ++ F.show_world(p0_w2()) ++ "\n"

def p1_w1() -> M.World:
  M.step(M.fresh_world(), M.WorkerStart{})

def p1_w2() -> M.World:
  M.step(p1_w1(), M.JobFinalFail{})

def p1() -> String:
  "P|-|S,F|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p1_w1()) ++ "|" ++ F.show_world(p1_w2()) ++ "\n"

def p2_w1() -> M.World:
  M.step(M.fresh_world(), M.WorkerStart{})

def p2_w2() -> M.World:
  M.step(p2_w1(), M.JobReclaimFail{})

def p2() -> String:
  "P|-|S,R|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p2_w1()) ++ "|" ++ F.show_world(p2_w2()) ++ "\n"

def p3_w1() -> M.World:
  M.step(M.fresh_world(), M.WorkerSucceed{})

def p3() -> String:
  "P|-|W|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p3_w1()) ++ "\n"

def p4_w1() -> M.World:
  M.step(M.fresh_world(), M.JobFinalFail{})

def p4() -> String:
  "P|-|F|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p4_w1()) ++ "\n"

def p5_w1() -> M.World:
  M.step(M.fresh_world(), M.JobReclaimFail{})

def p5() -> String:
  "P|-|R|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p5_w1()) ++ "\n"

def p6_w1() -> M.World:
  M.step(M.fresh_world(), M.WorkerStart{})

def p6_w2() -> M.World:
  M.step(p6_w1(), M.WorkerStart{})

def p6_w3() -> M.World:
  M.step(p6_w2(), M.WorkerSucceed{})

def p6() -> String:
  "P|-|S,S,W|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p6_w1()) ++ "|" ++ F.show_world(p6_w2()) ++ "|" ++ F.show_world(p6_w3()) ++ "\n"

def p7_w1() -> M.World:
  M.step(M.fresh_world(), M.WorkerStart{})

def p7_w2() -> M.World:
  M.step(p7_w1(), M.WorkerSucceed{})

def p7_w3() -> M.World:
  M.step(p7_w2(), M.JobFinalFail{})

def p7() -> String:
  "P|-|S,W,F|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p7_w1()) ++ "|" ++ F.show_world(p7_w2()) ++ "|" ++ F.show_world(p7_w3()) ++ "\n"

def p8_w1() -> M.World:
  M.step(M.fresh_world(), M.WorkerStart{})

def p8_w2() -> M.World:
  M.step(p8_w1(), M.WorkerSucceed{})

def p8_w3() -> M.World:
  M.step(p8_w2(), M.JobReclaimFail{})

def p8() -> String:
  "P|-|S,W,R|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p8_w1()) ++ "|" ++ F.show_world(p8_w2()) ++ "|" ++ F.show_world(p8_w3()) ++ "\n"

def p9_w1() -> M.World:
  M.step(M.fresh_world(), M.WorkerStart{})

def p9_w2() -> M.World:
  M.step(p9_w1(), M.JobFinalFail{})

def p9_w3() -> M.World:
  M.step(p9_w2(), M.JobFinalFail{})

def p9() -> String:
  "P|-|S,F,F|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p9_w1()) ++ "|" ++ F.show_world(p9_w2()) ++ "|" ++ F.show_world(p9_w3()) ++ "\n"

def p10_w1() -> M.World:
  M.step(M.fresh_world(), M.WorkerStart{})

def p10_w2() -> M.World:
  M.step(p10_w1(), M.JobReclaimFail{})

def p10_w3() -> M.World:
  M.step(p10_w2(), M.WorkerStart{})

def p10() -> String:
  "P|-|S,R,S|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p10_w1()) ++ "|" ++ F.show_world(p10_w2()) ++ "|" ++ F.show_world(p10_w3()) ++ "\n"

def p11_w1() -> M.World:
  M.step(M.fresh_world(), M.WorkerStart{})

def p11_w2() -> M.World:
  M.step(p11_w1(), M.JobFinalFail{})

def p11_w3() -> M.World:
  M.step(p11_w2(), M.JobReclaimFail{})

def p11() -> String:
  "P|-|S,F,R|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p11_w1()) ++ "|" ++ F.show_world(p11_w2()) ++ "|" ++ F.show_world(p11_w3()) ++ "\n"

def p12_w1() -> M.World:
  M.step(M.fresh_world(), M.PreviewSweep{})

def p12() -> String:
  "P|-|K|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p12_w1()) ++ "\n"

def p13_w1() -> M.World:
  M.step(M.fresh_world(), M.JobVanished{})

def p13() -> String:
  "P|-|V|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p13_w1()) ++ "\n"

def p14_w1() -> M.World:
  M.step(M.fresh_world(), M.JobVanished{})

def p14_w2() -> M.World:
  M.step(p14_w1(), M.PreviewSweep{})

def p14() -> String:
  "P|-|V,K|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p14_w1()) ++ "|" ++ F.show_world(p14_w2()) ++ "\n"

def p15_w1() -> M.World:
  M.step(M.fresh_world(), M.PreviewSweep{})

def p15_w2() -> M.World:
  M.step(p15_w1(), M.JobFinalFail{})

def p15() -> String:
  "P|-|K,F|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p15_w1()) ++ "|" ++ F.show_world(p15_w2()) ++ "\n"

def p16_w1() -> M.World:
  M.step(M.fresh_world(), M.WorkerStart{})

def p16_w2() -> M.World:
  M.step(p16_w1(), M.PreviewSweep{})

def p16() -> String:
  "P|-|S,K|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p16_w1()) ++ "|" ++ F.show_world(p16_w2()) ++ "\n"

def p17_w1() -> M.World:
  M.step(M.fresh_world(), M.WorkerStart{})

def p17_w2() -> M.World:
  M.step(p17_w1(), M.JobVanished{})

def p17() -> String:
  "P|-|S,V|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p17_w1()) ++ "|" ++ F.show_world(p17_w2()) ++ "\n"

def p18_w1() -> M.World:
  M.step(M.fresh_world(), M.WorkerStart{})

def p18_w2() -> M.World:
  M.step(p18_w1(), M.JobVanished{})

def p18_w3() -> M.World:
  M.step(p18_w2(), M.PreviewSweep{})

def p18() -> String:
  "P|-|S,V,K|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(p18_w1()) ++ "|" ++ F.show_world(p18_w2()) ++ "|" ++ F.show_world(p18_w3()) ++ "\n"

def f0_w1() -> M.World:
  M.step(M.fresh_world(), M.SourceActivate{})

def f0() -> String:
  "S|fresh|A|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(f0_w1()) ++ "\n"

def f1_w1() -> M.World:
  M.step(M.fresh_world(), M.SourceConfigEdit{})

def f1() -> String:
  "S|fresh|E|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(f1_w1()) ++ "\n"

def f2_w1() -> M.World:
  M.step(M.fresh_world(), M.SourceDisable{})

def f2() -> String:
  "S|fresh|D|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(f2_w1()) ++ "\n"

def f3_w1() -> M.World:
  M.step(M.fresh_world(), M.SourceDisable{})

def f3_w2() -> M.World:
  M.step(f3_w1(), M.SourceActivate{})

def f3() -> String:
  "S|fresh|DA|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(f3_w1()) ++ "|" ++ F.show_world(f3_w2()) ++ "\n"

def f4_w1() -> M.World:
  M.step(M.fresh_world(), M.SourceActivate{})

def f4_w2() -> M.World:
  M.step(f4_w1(), M.SourceActivate{})

def f4() -> String:
  "S|fresh|AA|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(f4_w1()) ++ "|" ++ F.show_world(f4_w2()) ++ "\n"

def f5_w1() -> M.World:
  M.step(M.fresh_world(), M.SourceConfigEdit{})

def f5_w2() -> M.World:
  M.step(f5_w1(), M.SourceConfigEdit{})

def f5() -> String:
  "S|fresh|EE|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(f5_w1()) ++ "|" ++ F.show_world(f5_w2()) ++ "\n"

def f6_w1() -> M.World:
  M.step(M.fresh_world(), M.SourceDisable{})

def f6_w2() -> M.World:
  M.step(f6_w1(), M.SourceConfigEdit{})

def f6() -> String:
  "S|fresh|DE|" ++ F.show_world(M.fresh_world()) ++ "|" ++ F.show_world(f6_w1()) ++ "|" ++ F.show_world(f6_w2()) ++ "\n"

def t0_w1() -> M.World:
  M.step(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}, M.SourceActivate{})

def t0() -> String:
  "S|tested|A|" ++ F.show_world(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}) ++ "|" ++ F.show_world(t0_w1()) ++ "\n"

def t1_w1() -> M.World:
  M.step(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}, M.SourceActivate{})

def t1_w2() -> M.World:
  M.step(t1_w1(), M.SourceActivate{})

def t1() -> String:
  "S|tested|AA|" ++ F.show_world(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}) ++ "|" ++ F.show_world(t1_w1()) ++ "|" ++ F.show_world(t1_w2()) ++ "\n"

def t2_w1() -> M.World:
  M.step(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}, M.SourceDisable{})

def t2_w2() -> M.World:
  M.step(t2_w1(), M.SourceActivate{})

def t2() -> String:
  "S|tested|DA|" ++ F.show_world(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}) ++ "|" ++ F.show_world(t2_w1()) ++ "|" ++ F.show_world(t2_w2()) ++ "\n"

def t3_w1() -> M.World:
  M.step(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}, M.SourceConfigEdit{})

def t3() -> String:
  "S|tested|E|" ++ F.show_world(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}) ++ "|" ++ F.show_world(t3_w1()) ++ "\n"

def t4_w1() -> M.World:
  M.step(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}, M.SourceConfigEdit{})

def t4_w2() -> M.World:
  M.step(t4_w1(), M.SourceActivate{})

def t4() -> String:
  "S|tested|EA|" ++ F.show_world(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}) ++ "|" ++ F.show_world(t4_w1()) ++ "|" ++ F.show_world(t4_w2()) ++ "\n"

def t5_w1() -> M.World:
  M.step(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}, M.SourceActivate{})

def t5_w2() -> M.World:
  M.step(t5_w1(), M.SourceConfigEdit{})

def t5() -> String:
  "S|tested|AE|" ++ F.show_world(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}) ++ "|" ++ F.show_world(t5_w1()) ++ "|" ++ F.show_world(t5_w2()) ++ "\n"

def t6_w1() -> M.World:
  M.step(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}, M.SourceDisable{})

def t6_w2() -> M.World:
  M.step(t6_w1(), M.SourceConfigEdit{})

def t6_w3() -> M.World:
  M.step(t6_w2(), M.SourceActivate{})

def t6() -> String:
  "S|tested|DEA|" ++ F.show_world(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}) ++ "|" ++ F.show_world(t6_w1()) ++ "|" ++ F.show_world(t6_w2()) ++ "|" ++ F.show_world(t6_w3()) ++ "\n"

def t7_w1() -> M.World:
  M.step(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}, M.SourceActivate{})

def t7_w2() -> M.World:
  M.step(t7_w1(), M.SourceActivate{})

def t7_w3() -> M.World:
  M.step(t7_w2(), M.SourceDisable{})

def t7_w4() -> M.World:
  M.step(t7_w3(), M.SourceActivate{})

def t7() -> String:
  "S|tested|AADA|" ++ F.show_world(M.World{M.SrcDraft{}, M.PrevSucceeded{}, M.CfgMatch{}, M.JobNone{}}) ++ "|" ++ F.show_world(t7_w1()) ++ "|" ++ F.show_world(t7_w2()) ++ "|" ++ F.show_world(t7_w3()) ++ "|" ++ F.show_world(t7_w4()) ++ "\n"

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(p0() ++ p1() ++ p2() ++ p3() ++ p4() ++ p5() ++ p6() ++ p7() ++ p8() ++ p9() ++ p10() ++ p11() ++ p12() ++ p13() ++ p14() ++ p15() ++ p16() ++ p17() ++ p18() ++ f0() ++ f1() ++ f2() ++ f3() ++ f4() ++ f5() ++ f6() ++ t0() ++ t1() ++ t2() ++ t3() ++ t4() ++ t5() ++ t6() ++ t7())