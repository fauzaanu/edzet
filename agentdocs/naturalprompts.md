# Natural Human Prompts for Edzet Demos & Use Cases

Real users do not write numbered specifications, `.edzet` filenames, or explicit tool instructions. Every demo and end-to-end test prompt should sound like a busy person actually typing into Chat — and should force Edzet to solve a genuinely hard, multi-feature problem from a blank project.

---

## Rules for Writing Natural Prompts

1. **Write like a human, not a spec sheet.**
   - Casual, slightly rushed, lowercase is fine. No numbered step lists, no Markdown formatting, no corporate filler.
2. **Never mention `.edzet` filenames or exact URLs.**
   - Humans say *"draft me a polite email in a separate doc"* or *"make a quick sheet"*, not *"create `Formal-HR-Email.edzet` and check `presidency.gov.mv`"*. Let Edzet choose filenames and find primary sources on its own.
3. **Never write *"can u use subagents to..."*.**
   - When sub-agents are turned on in Edzet, the system prompt already instructs the AI to parallelize multi-track work automatically. If you ever want an explicit nudge, just tack *"use subagents"* casually at the very end — never weave it into the middle of the sentence.
4. **Span multiple features in every use case.**
   - Don't showcase Docs, Sheets, Browser, Design, or Canvas in isolation. Real problems naturally combine live web research + a spreadsheet with formulas/charts + a styled 1-page HTML Design summary or separate doc + a poster/invite + an Infinite Canvas tying the whole plan together.
5. **Start from a blank project whenever possible.**
   - Watching Edzet go from zero files to a complete, researched, multi-document workspace proves the real product far better than editing pre-baked sample files.
6. **Pick genuinely hard, high-word-of-mouth problems.**
   - Adapt recurring real questions from communities like `r/maldives` — especially practical, high-stakes workflows that women deal with and naturally share with friends and family (workplace/maternity rights, small Instagram businesses & FX math, debt-free wedding planning, renting in Malé/Hulhumalé, international scholarships, healthcare/Aasandha).
   - Keep the problem grounded in real local details (MVR, BML, Malé/Hulhumalé, Maldives law) while remaining clear and relatable to international viewers too.

---

## Anti-Patterns vs. Natural Prompts

| Avoid (Machine Prompting) | Use Instead (Natural Human Prompting) |
| --- | --- |
| *"1. Have sub-agent A browse `presidency.gov.mv`... 2. Update `Maternity-Brief.edzet`... 3. Create `Leave-Pay.edzet`..."* | *"i work at a private company in malé and just told hr i'm pregnant. they said i only get 30 days paid maternity leave... check what the actual maldives law says, break it down vs what hr claimed, draft me a polite email in a separate doc, make a quick sheet for my leave dates and pay, and put everything on a canvas"* |
| *"Can you use subagents to look up Maldives Customs HS tariff codes for 5 SKUs..."* | *"thinking of starting a small instagram k-beauty shop in malé importing beauty of joseon sunscreen, anua toner... check actual maldives customs duty/gst and bml card vs street dollar rates, make a sheet figuring out my real landed cost..."* |
| *"Add a 4-row table comparing Q3 and Q4 revenue."* | Real, messy, high-stakes problems where we don't even know the exact answer beforehand and Edzet has to research, verify, calculate, and design the deliverables live. |

---

## Ready-to-Run Natural Prompts (Multi-Feature Use Cases)

### 1. Maternity Leave & HR Response (Malé Private Sector)
*Spans: Browser + Reading Trails, Legal Breakdown Doc, Separate HR Email Doc, Leave/Pay Spreadsheet, Infinite Canvas*

```text
i work at a private company in malé and just told hr i'm pregnant. they said i only get 30 days paid maternity leave and hinted my probation/contract renewal might get paused, and want my reply by thursday. check what the actual maldives law says, break it down vs what hr claimed, draft me a polite but firm email in a separate doc, make a quick sheet for my leave dates and pay, and put everything on a canvas so i can see the whole plan
```

---

### 2. Debt-Free Intimate Maldivian Nikkah + Honeymoon vs. 250-Guest Hall Reception
*Spans: Browser research, Dual-Budget Spreadsheet + Chart, Styled 1-Page HTML Design Plan for Parents, Minimalist Nikkah Invite Card (Design), Infinite Canvas*

```text
we're getting married in malé later this year and both families are pushing for a 250-guest hall reception, which honestly feels like it'll put us in debt. we really want a simple court nikkah, an intimate 40-person family dinner, and a proper honeymoon instead. check realistic malé/hulhumalé hall, catering, dress/makeup and photographer costs vs an intimate dinner + sri lanka or local resort honeymoon, build a sheet comparing both budgets with a chart showing how much we'd save, write a respectful 1-page plan styled nicely so we can show our parents, design a minimalist emerald nikkah invite card, and put everything on a canvas
```

---

### 3. Instagram K-Beauty Shop Launch Kit (BML Official vs. Parallel USD Math)
*Spans: Browser (Customs/GST/BML/FX), Landed-Cost & Margin Spreadsheet + Chart, Styled HTML Design Customer Price List, Instagram Launch Poster (Design), Infinite Canvas*

```text
thinking of starting a small instagram k-beauty shop in malé importing beauty of joseon sunscreen, anua toner, cosrx snail mucin, laneige lip mask and the ordinary niacinamide from yesstyle (about 20 each, roughly $8 to $19 a piece). check actual maldives customs duty/gst and bml card vs street dollar rates, make a sheet figuring out my real landed cost and what mvr prices i need to actually make 30% profit with a chart showing what happens if i restock at street rate, design a cute clean price list i can send customers, make an instagram launch poster, and put everything on a canvas
```

---

### 4. Renting Your First Place in Malé vs. Hulhumalé Phase 1 vs. Phase 2
*Spans: Browser (current rental/utility estimates), Monthly Budget Spreadsheet + Sankey Flow Chart, Apartment Viewing Checklist Doc, Move-In Plan Canvas*

```text
i'm making around mvr 22,000 a month in malé and finally want to move out on my own instead of staying with extended family. compare realistic 1-room and shared 2-room rent across malé, hulhumalé phase 1 and phase 2 plus stelco, mwsc, wifi, groceries and ferry/bus commute, build a budget sheet with a sankey chart showing where my salary actually goes and how much i can save including ramadan bonus, make a printable apartment inspection checklist doc so i don't get burned on deposits, and lay out my move-out plan on a canvas
```

---

### 5. Fully Funded International Scholarships for Maldivian Women
*Spans: Browser (real 2026/2027 deadlines & eligibility), Scholarship Comparison & Timeline Spreadsheet, Personal Statement Outline Doc, Slide Deck or Visual Application Board (Canvas)*

```text
i graduated with a bachelor's in business in malé with a 3.4 gpa and 2 years work experience and want to apply for a fully funded master's abroad next year without relying on a government bond. find real scholarships open to maldivians right now (like chevening, australia awards, commonwealth, mext or others), put them in a comparison sheet with deadlines, ielts/gpa requirements and stipends, draft a strong personal statement outline in a doc, and map my 6-month prep timeline on a canvas
```

---

### 6. Navigating Maternity & Specialist Care: Malé Hospitals vs. Aasandha Overseas
*Spans: Browser (Aasandha referral rules & hospital options), Out-of-Pocket Cost Comparison Spreadsheet, Styled Printable Doctor Questions & Packing Checklist (HTML Design), Care Plan Canvas*

```text
i'm 20 weeks pregnant in malé and trying to decide whether to deliver locally (igmh, dharumavantha, tree top, or adk) or look into going abroad for specialist follow-up under aasandha. check how aasandha coverage and referrals actually work for maternity and what typical out-of-pocket costs look like for delivery packages, flights and stay, compare the options in a clear sheet, make a clean printable doc of questions to ask my ob-gyn and what documents to keep ready, and put the whole care plan on a canvas
```

---

### 7. Public Transport (MTCC RTL Bus & Ferry) vs. Buying a Scooter (Cash vs. Installment)
*Spans: Proactive Sub-Agents + Browser (MTCC RTL fares, scooter prices, BML/MIB/MFLC installments, license/insurance/fuel), 3-Year Cost & Break-Even Spreadsheet + Chart, Styled 1-Page HTML Design Family Breakdown, First-Time Buyer Checklist Doc, Infinite Canvas*

```text
i live in hulhumale phase 2 and commute to male 5 days a week for work. taking the rtl bus and ferry every day is eating my time and i still end up paying for taxis when it rains or i'm late, so i'm thinking of buying a honda scoopy instead (either saving up cash or doing an installment plan). check actual mtcc rtl bus/ferry fares and real scooter prices, installment schemes, license, insurance, fuel and maintenance costs in male, make a 3-year cost and break-even sheet with a chart comparing public transport vs cash vs installment, write a clean 1-page breakdown styled nicely so i can go through it with my family, make a practical first-time buyer checklist doc, and put everything on a canvas
```

---

## Running Any Prompt via the CLI Runner

```sh
# Run any single prompt directly (auto-generates .mp4 + .png, unlimited wait, 1x end showcase)
node site/demos/record.mjs \
  --prompt "we're getting married in malé later this year..." \
  --project "Nikkah Plan" \
  --out site/public/video/features/nikkah.mp4

# Or drop prompts into a plain text/markdown file separated by --- and run them all
node site/demos/record.mjs --prompts my-prompts.md --out-dir ./demos-out
```
