# Controlled replays

A controlled replay is a custom game where the player does one known action at
a noted time. Comparing it with the binary isolates the bytes that carry that
action. These 12 protocols target the fields that the match corpus could not
settle (see `BINARY_FORMAT.md`; hypothesis ids refer to the reverse-engineering
passes).

**Want to help?** Record one protocol, note the timer for each action, and open
an issue with the `.rec` file (or a link to it) and your notes. Only record
games where every player agrees to share the replay.

## Common rules

- Custom game, Bomb mode, full preparation phase. Map **Chalet** unless stated otherwise.
- A = the recording account; D (D1, D2) = the targets. Friendly fire on if possible.
- For every action, note the time shown on the round timer, to the second (± 1 s). Leave at least 10 s between actions.
- One replay (one round) per protocol. Tell us the season and game version.

| # | Goal (hypotheses) | Operators | Actions and times (time remaining) | Expected in the binary |
|---|---|---|---|---|
| C1 | DBNO, revive, finish, bleed-out (H-321 to H-324) | A: Ash; D: Doc + Rook | 2:50 A shoots D1 in the body (DBNO). 2:40 D2 revives D1. 2:30 A downs D1 again. 2:20 A finishes D1 (shot). 2:10 A downs D2 and waits for the bleed-out without shooting. | `PlayerLifeState` 3 when down, 2 after revive (Health 20), 4 at death; `DBNOProgress` up to 1 during bleed-out; player-block word `+0x004` set to 1 only at death |
| C2 | Health: non-lethal damage, overheal (H-321, H-325) | A: Ash; D: Doc; second round A: Finka | 2:50 D takes non-lethal damage (fall, grenade). 2:40 Doc heals D above max. 2:30 (Finka round) Adrenal Surge. 2:20 D killed by a headshot. | `PlayerLifeState` 1 (overheal) with Health > MaxHealth; `0xD961FC99` = 1 on each drop; `0xDAD23F01` = MaxHealth + 20 |
| C3 | Aim down sights and lean (`+0x150`, `+0x0B0`; H-224) | A: Ash, alone | Stand still at spawn. 2:55 ADS 5 s. 2:45 lean left 5 s. 2:35 lean right 5 s. 2:25 ADS + lean left 5 s. | `+0x150` = 1 while aiming; `+0x0B0` = −90 / +90; `+0x0FC` = 1 while leaning |
| C4 | Stance and sprint (H-207, H-225) | A: Ash, alone | 2:55 crouch 5 s. 2:45 prone 5 s. 2:35 stand. 2:30 sprint 5 s in a straight line. 2:20 slow walk 5 s. | speed `+0x140`; angle words `+0x0D4`, `+0x0F8`, `+0x180`, `+0x11C` |
| C5 | Shots and reload (block `0xAA075363`; H-228) | A: Ash | 2:55 3 single shots. 2:45 full magazine burst. 2:35 empty reload. 2:25 5 shots then tactical reload. 2:15 secondary weapon, 3 shots. 2:05 back to primary. | `+0x04` toggles 4 ↔ 5 on each shot; reload state aligned with ammo |
| C6 | Held item (`+0x078`; H-226, H-227) | A: Ash; D: Mute | A: 2:55 primary gadget out 5 s; 2:45 drone out 5 s; 2:35 back to weapon. D (prep): 0:40 open cameras 5 s; 0:30 place a jammer. | values of `+0x078` per item; target of the hand items' ref |
| C7 | Ability words (`+0x050`, `+0x088`, `+0x29C`; H-226) | A: Blitz then Buck; D: Clash | Blitz: 2:55 flash 1, 2:50 flash 2. Buck: 2:55 2 Skeleton Key shots, 2:45 Skeleton Key reload. Clash: 2:55 shield up 5 s, 2:45 taser 3 s. | words change at each action |
| C8 | Attacker group F (rappel, drone) | A: Thermite, Ace, Zofia | Each: 2:55 rappel (up 3 s, down 3 s), then 2:45 throw a drone. | words following the rappel; drone creation (class `0x16F69084`) |
| C9 | Head and hit zone (`+0x03C`, `+0x128`; H-223) | A: Ash; D: Rook without armour, Smoke | 2:50 headshot on D1. 2:40 leg shots on D2 until death. Note the zone of each shot. | `+0x03C` ∈ {1, 17} for the head; `+0x128` = 5 on a headshot |
| C10 | Visual effects (FXChannel; H-327, H-328) | one round per gadget, A alone on the map | Proximity alarm thrown and left 30 s; Lion EE-ONE-D; Solis; Denari; Thunderbird Kóna; drone scan (ping). Then replay one round with colour-blind mode and changed team colours. | FX instance created / destroyed at the action time; red / purple changes if it is a UI colour |
| C11 | Sounds (SoundChannel; H-331) | A: Ash, alone | 2:55 still 20 s; 2:35 walk 20 s; 2:15 crouch 20 s; 1:55 sprint 20 s; 1:35 10 single shots at a wall; 1:20 a grenade, a door opened, a wall destroyed. | category 4 more frequent while moving; category 1 on each impact; category 0 on the grenade |
| C12 | Spectator, drone, camera (ControllerChannel; H-326) | A: Ash (recorder); B: anyone | A uses a drone then a camera (times noted); A dies, then switches between spectator cameras at noted times. | items without `f&0x20` while spectating; `g&0x02` = observed player; `f&0x80` = observed entity (drone, camera) |
