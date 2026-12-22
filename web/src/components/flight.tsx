/** Local artwork. The sky fills the card, while the paper plane retains its aspect ratio. */
export function Flight() {
  return (
    <div className="flight" aria-hidden="true">
      <svg className="skyline" viewBox="0 0 1160 236" preserveAspectRatio="none">
        <defs>
          <linearGradient id="sky" x1="0" x2="1" y1=".7" y2=".45">
            <stop stopColor="#eff6ff"/>
            <stop offset=".34" stopColor="#dfedff"/>
            <stop offset=".72" stopColor="#a9d5ff"/>
            <stop offset="1" stopColor="#72b6ff"/>
          </linearGradient>
          <linearGradient id="horizon" x2="0" y2="1">
            <stop stopColor="#fff" stopOpacity="0"/>
            <stop offset="1" stopColor="#f4fbff" stopOpacity=".66"/>
          </linearGradient>
          <linearGradient id="mist" x1=".45" y1="0" x2=".5" y2="1">
            <stop stopColor="#fff" stopOpacity=".94"/>
            <stop offset="1" stopColor="#fff" stopOpacity=".07"/>
          </linearGradient>
          <linearGradient id="ridge" x1=".22" y1=".85" x2="1" y2=".62">
            <stop stopColor="#d6eaff"/>
            <stop offset=".62" stopColor="#96c7ff"/>
            <stop offset="1" stopColor="#689ff2"/>
          </linearGradient>
          <linearGradient id="alps" x1=".18" y1=".5" x2="1" y2="0">
            <stop stopColor="#c4e0ff"/>
            <stop offset=".62" stopColor="#76b0fc"/>
            <stop offset="1" stopColor="#4185eb"/>
          </linearGradient>
          <linearGradient id="near" x1="0" y1=".4" x2=".94" y2=".74">
            <stop stopColor="#7cb4fe"/>
            <stop offset="1" stopColor="#2a66dd"/>
          </linearGradient>
          <linearGradient id="veil" x1=".08" x2=".55" y1=".55" y2=".55">
            <stop stopColor="#eef5ff"/>
            <stop offset=".42" stopColor="#e6f1ff" stopOpacity=".94"/>
            <stop offset="1" stopColor="#e6f1ff" stopOpacity="0"/>
          </linearGradient>
        </defs>
        <path fill="url(#sky)" d="M0 0h1160v236H0z"/>
        <path fill="url(#horizon)" d="M0 0h1160v220H0z"/>
        {/* Wisps high above the mountain line */}
        <g fill="url(#mist)">
          <path opacity=".62" d="M350 82q24-8 58-8 7-10 21-10 20-23 46-6 17-5 29 11 44 0 75 7z"/>
          <path opacity=".75" d="M983 83q23-6 46-7 14-17 30-12 14-16 37-12 28-40 72-28v54Z"/>
          <path opacity=".5" d="M708 26q13-5 30-6 8-9 18-6 16-20 44-4 25-7 34 5l24 4z"/>
          <path opacity=".38" d="M555 118c20-9 51-4 68-13q9-7 29-4 15-13 32-9 35-37 72-9 28-9 45 14 20 0 37 7l-48 4Z"/>
        </g>
        <path fill="white" opacity=".55" d="M733 156c38-12 67-9 102-12q23-21 62-10 21-21 59-16 12-15 37-14 22-12 49-2 31-24 81-14l37 4v94z"/>
        <path fill="#fff" opacity=".91" d="m225 203 143-41 40 1 58-17 35 4 41-17 26 6 11-3 46 15 88-29 17 3 18-4 40 14 74 13 63-15 59 8 67-23 21 5 39-9 49 9v113H225Z"/>
        <path fill="#c4e1ff" d="m225 203 143-38 44 2 54-16 35 4 41-18 26 6 12-3 45 14 88-29-12 10 31-6 18-4 41 17 71 9 69-14 54 8 69-23 18 5 43-10 45 11v108H225Z"/>
        <path fill="url(#ridge)" d="m231 216 158-28 84-22 54 9 32-4 12 3 35-9 48-5 43 8 55-14 16 3 43-10 35 5 43 13 49-13 82-16 70-28 70 21v107H231Z"/>
        <path fill="#f7fbff" opacity=".8" d="m422 186 142-10 59 7 59-3 43 10 131 4 64-6 103 7-113 15-215 3Z"/>
        <path fill="url(#alps)" d="m240 236 99-19 85-20 59-4 32-9 27 2 49-12 77 19 46 6 57-6 84-21 34 6 40-7 33-14 45-5 48-14 31-6 43-21 31-12v137Z"/>
        <path fill="#e3f2ff" opacity=".75" d="m591 174 77 19 46 6 38 8-70-6-48-12-18-1-19-8-11-1-11 2z"/>
        <path fill="#80bafe" d="m855 172-15 12-21 6 21-3 25-10 12 3 12-2z"/>
        <path fill="#598fef" opacity=".71" d="m728 236 91-26 73-11 53-17 27-4 60-18 23-1 64-19 41-16v112Z"/>
        <path fill="#a1ceff" d="m310 236 126-15 48-10 77-2 56-7 115 16 93 18Z"/>
        <path fill="url(#near)" d="M595 236l62-10 51-5 48-10 48-5 24-5 38-2 71-15 21-8 25-5 54-4 13-5 15 1 45-17 50-12v102Z"/>
        <path fill="#a7d1ff" opacity=".35" d="m650 236 112-15 66-20 38-2 71-15-56 18-45 6-52 17z"/>
        <path fill="#184cbf" opacity=".68" d="m879 236 52-12 39-15 57-10 36-14 34-3 35-12 28-14v80Z"/>
        <path fill="url(#veil)" d="M0 0h1160v236H0z"/>
      </svg>
      <svg className="flight-path" viewBox="0 0 700 236" fill="none">
        <defs>
          <linearGradient id="track">
            <stop stopColor="#4684ee" stopOpacity="0"/>
            <stop offset=".48" stopColor="#528bfc"/>
            <stop offset="1" stopColor="#3268ef"/>
          </linearGradient>
          <linearGradient id="wing" x1=".22" y1=".76" x2=".59" y2=".2">
            <stop stopColor="#f4faff"/><stop offset="1" stopColor="white"/>
          </linearGradient>
          <linearGradient id="fold" x1=".5" y1=".9" x2=".3" y2=".22">
            <stop stopColor="#204cd2"/><stop offset="1" stopColor="#6f9cfd"/>
          </linearGradient>
          <linearGradient id="edge" x1=".55" y1=".95" x2=".58" y2="0">
            <stop stopColor="#91baff"/><stop offset="1" stopColor="#f9fdff"/>
          </linearGradient>
          <linearGradient id="front" x1=".41" y1=".99" x2=".41" y2="0">
            <stop stopColor="#daebff"/><stop offset=".7" stopColor="#fff"/>
          </linearGradient>
        </defs>
        <path d="M-16 179C55 142 90 172 174 148C252 126 253 65 211 75C159 88 191 201 362 130L465 92" stroke="url(#track)" strokeWidth="2" strokeLinecap="round" strokeDasharray="5 7"/>
        <g className="plane">
          <path fill="url(#wing)" d="M368 63 558 31 434 95Z"/>
          <path fill="url(#fold)" d="M434 95 558 31 450 145Z"/>
          <path fill="url(#edge)" d="M450 145 558 31 459 105Z"/>
          <path fill="#2257cf" d="m450 145 9-40 31 20Z"/>
          <path fill="url(#front)" d="M459 105 558 31 527 158Z"/>
          <path stroke="#fff" strokeWidth="1.4" strokeLinejoin="round" d="m459 105 99-74-31 127zM368 63l190-32-124 64z"/>
        </g>
        <g fill="white">
          <path d="M314 34q0 7 7 7-7 0-7 7 0-7-7-7 7 0 7-7M611 83q0 8 8 8-8 0-8 8 0-8-8-8 8 0 8-8M355 96q0 5 5 5-5 0-5 5 0-5-5-5 5 0 5-5"/>
          <circle cx="582" cy="66" r="2.2"/><circle cx="284" cy="61" r="2.2"/>
        </g>
      </svg>
    </div>
  );
}
