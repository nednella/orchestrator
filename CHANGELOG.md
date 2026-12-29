# Changelog

## [0.25.0](https://github.com/nednella/orchestrator/compare/v0.24.0...v0.25.0) (2026-12-29)


### Features

* **ui:** update the provider logos and colours ([90fcf7b](https://github.com/nednella/orchestrator/commit/90fcf7b7d30cee65234866e6398078a5a21b5ec0))
* **usage:** leave out antigravity's limits for claude and gpt models ([7946b8a](https://github.com/nednella/orchestrator/commit/7946b8a0628a53dbe976e96938b14314d59d33e7))
* **usage:** show the plan limits in T3 Code's current design ([079d398](https://github.com/nednella/orchestrator/commit/079d39890c67bf08811e9fa9f9e47e2a52da6792))


### Bug Fixes

* **agents:** say why a codex ended at its start ([19047aa](https://github.com/nednella/orchestrator/commit/19047aa9ba44ed5ddb72d43f2f27351a5e647a90))
* **agents:** show only the changed lines of a codex edit ([eec546f](https://github.com/nednella/orchestrator/commit/eec546f8df7faeda74ccb9a4359d0d272e24c3e6))
* **agents:** show the question of a codex thread as a card ([3483623](https://github.com/nednella/orchestrator/commit/34836233e2f18cabb5e79a0ffc4ebf3cb90ed15c))
* **threads:** show a thread as waiting while its subagent asks ([6381df6](https://github.com/nednella/orchestrator/commit/6381df6ddc91abafa4ebcd10e622434d7024e912))
* **threads:** stop a start without making a wrong branch ([bc24c5f](https://github.com/nednella/orchestrator/commit/bc24c5f72e703cd36db282db2d2b70d67b7a027b))
* **ui:** count no line after the last line break of an edit ([74348ba](https://github.com/nednella/orchestrator/commit/74348bac87cc31c8164fcd02000b398ac0ee6673))
* **usage:** count only a fork's own tokens ([2d47d0c](https://github.com/nednella/orchestrator/commit/2d47d0c78a99299bc33ba56f026a272b8884bb20))

## [0.24.0](https://github.com/nednella/orchestrator/compare/v0.23.1...v0.24.0) (2026-12-29)


### Features

* **agents:** fork a codex thread, also into a side chat ([aa1979e](https://github.com/nednella/orchestrator/commit/aa1979e4224a80f62f352c4cb559778d8427ccb0))
* **agents:** give codex the orchestrator tools ([53c988b](https://github.com/nednella/orchestrator/commit/53c988bc32289bd8dc0fdc3cfe2255703ce6ad3c))
* **agents:** give codex's commands the app's variables ([09a0818](https://github.com/nednella/orchestrator/commit/09a081843dcb32c3bf018c96fbc4956ac9264ccb))
* **agents:** go back to before a message in a codex thread ([b6b313d](https://github.com/nednella/orchestrator/commit/b6b313d271bf49761c6b586d7e21f1165a71f593))
* **agents:** have codex read a project's rules whole ([dc2c3f5](https://github.com/nednella/orchestrator/commit/dc2c3f5c9c663aa0b23bef5bd0f0960736a92121))
* **agents:** have the owner answer what codex asks ([3997bf9](https://github.com/nednella/orchestrator/commit/3997bf98d405576625b44da4e6069dab66265a60))
* **agents:** list the models and levels of codex ([1793ce1](https://github.com/nednella/orchestrator/commit/1793ce130b85dd5431122b7efad5148184041fb7))
* **agents:** offer codex in the app ([0e6dd2d](https://github.com/nednella/orchestrator/commit/0e6dd2df3b9ddc2853c9a6974180b19509a7d325))
* **agents:** read the plan limits of codex ([0f8fad1](https://github.com/nednella/orchestrator/commit/0f8fad1701dede39646e6ce331833b5e9a4a1b3f))
* **agents:** run codex app-server behind a connector ([56aa4f6](https://github.com/nednella/orchestrator/commit/56aa4f6a13cf2f1c18f7f63728100ee9b762f6be))
* **agents:** run each codex turn in the sandbox of the thread's access ([3e32f0f](https://github.com/nednella/orchestrator/commit/3e32f0f18bafb44624a49d31849b36493ed14f20))
* **agents:** run in codex unasked what every thread may run unasked ([83df664](https://github.com/nednella/orchestrator/commit/83df664695e483a78c60b438c1a293a27f66d0e4))
* **agents:** show codex's questions to the owner ([b14e137](https://github.com/nednella/orchestrator/commit/b14e1376b16f49fc585617105f470ae117422811))
* **agents:** show codex's subagents in the thread's chat ([2743563](https://github.com/nednella/orchestrator/commit/2743563d96edd96c11f5c7640bbcf3223468c682))
* **agents:** stop a codex command that the owner allowed ([20932a5](https://github.com/nednella/orchestrator/commit/20932a505c7e91397ce99104267a801dbc55f724))
* **agents:** tell codex which commands fail in its sandbox ([4f36f06](https://github.com/nednella/orchestrator/commit/4f36f064c7d9bdacdcc326e39dc9bd2620519372))
* **chat:** hide what the owner types for a secret question ([7b1b767](https://github.com/nednella/orchestrator/commit/7b1b76770922f20b39000d0d563b21e002f713e5))
* **chat:** show what an approval lets run beside its call ([41d4013](https://github.com/nednella/orchestrator/commit/41d401386a0fa743773f12d83f136c4ddf53f034))
* **host:** end the work of an agent that starts no turn at a subagent's end ([a874c8d](https://github.com/nednella/orchestrator/commit/a874c8dbd6675e5f07dafe62c3e0dd51c2d326dd))
* **host:** keep the answer to a secret question out of the chat log ([a920920](https://github.com/nednella/orchestrator/commit/a92092000f54437c13ddd5bb74f8b372d850afb9))
* **limits:** say when an agent gives no plan limits ([c092790](https://github.com/nednella/orchestrator/commit/c092790981971da863147f17a27c0a58619423e9))
* **mock:** add codex to the mock app ([d937aa0](https://github.com/nednella/orchestrator/commit/d937aa0842f25791276e9bd964d1eb5ed07c098c))
* **mock:** end the subagents of codex's threads quietly ([e739e75](https://github.com/nednella/orchestrator/commit/e739e7516c1ac29cbc4358cefe2550f3cdb705c6))
* **mock:** fork and edit the codex threads of the mock app ([1fc0782](https://github.com/nednella/orchestrator/commit/1fc07827ebf6dd45c672c4e87767a34f46a7f725))
* **threads:** say when an agent runs commands that only read unasked ([2d9d66b](https://github.com/nednella/orchestrator/commit/2d9d66b8da3d5444f1d21f748787f17c245840a6))
* **threads:** show an agent that has no mark or colour of its own ([008460d](https://github.com/nednella/orchestrator/commit/008460d56a5714f9f68330951ede45926f5efd0c))
* **ui:** give codex a mark and a colour ([68b3333](https://github.com/nednella/orchestrator/commit/68b3333cf37461619fb7fd7be8be7788f36198dd))
* **usage:** count the tokens of subagents in a chat log apart ([adbdc7c](https://github.com/nednella/orchestrator/commit/adbdc7c3fa25598ea4f780ff0e59e523f0ebaa4c))


### Bug Fixes

* **agents:** keep the thread's token out of the pane and of all that agy says ([4ff9d8f](https://github.com/nednella/orchestrator/commit/4ff9d8f0f61a70ae090ab8e23a3fdb1cef202bd0))
* **agents:** send the reason of a denial again when codex refuses its turn ([68b22e9](https://github.com/nednella/orchestrator/commit/68b22e92ff4b4c3a7a4755d4c04da78dd2916557))
* **chat:** name the thread's agent in the fast mode and terminal notes ([c8c8e61](https://github.com/nednella/orchestrator/commit/c8c8e61e79b23866a538c48a1be14ea52252033b))
* **desktop:** find every agent's command when the app starts from Finder ([008861d](https://github.com/nednella/orchestrator/commit/008861db724f7d7cd869b85ac61f39756ca856ca))
* **desktop:** start when a shell profile leaves a process running ([d973eba](https://github.com/nednella/orchestrator/commit/d973eba62b22c885ee4c0ed7eda55a837c303a04))
* **orchestration:** take no subagent's words for its thread's ([88b9082](https://github.com/nednella/orchestrator/commit/88b9082631c029979bec412b629ad5b2f4275125))
* **threads:** wake a young thread with its own conversation ([2afa092](https://github.com/nednella/orchestrator/commit/2afa092e1e173f12faafdfd37f66caab2d647c18))
* **ui:** keep the model menu inside the window ([3c9a92d](https://github.com/nednella/orchestrator/commit/3c9a92dd13c174acbd024089c9ed02cf9a942a91))
* **ui:** say of each access what every agent does ([0296c3e](https://github.com/nednella/orchestrator/commit/0296c3e1851c7e4ca88f7532b64790fbc5228380))

## [0.23.1](https://github.com/nednella/orchestrator/compare/v0.23.0...v0.23.1) (2026-12-29)


### Bug Fixes

* **agy:** keep a message that a stop overtook when the old reply goes on ([f6e58b0](https://github.com/nednella/orchestrator/commit/f6e58b08f4f725d1a9b7cf3754c58640e9ec5335))
* **agy:** run a message next that agy took in just after the owner's stop ([fa17000](https://github.com/nednella/orchestrator/commit/fa1700083fce3bbe2ab507f5fc94f0f654a835e3))
* **browser:** keep the saved port while processes start ([74a8192](https://github.com/nednella/orchestrator/commit/74a81926cc9730418a1fe2c5e5b557412d253233))
* **threads:** change the model of a thread with fast mode without a hang ([8a5ae31](https://github.com/nednella/orchestrator/commit/8a5ae3128392acf7c5df185a2332214d1863138c))

## [0.23.0](https://github.com/nednella/orchestrator/compare/v0.22.1...v0.23.0) (2026-12-29)


### Features

* **agents:** fork, side chats and edit from here on Antigravity ([8633bd6](https://github.com/nednella/orchestrator/commit/8633bd6882fad179186675c6570ec75760a14483))
* **agents:** name the model whose effort is wrong ([9b42a62](https://github.com/nednella/orchestrator/commit/9b42a624a4ba68c2f6ddb4f0c44280ac0cdc1728))
* **agents:** start and run threads on Antigravity ([5d75b17](https://github.com/nednella/orchestrator/commit/5d75b173117c7d69a708189487217130bb2da95d))
* **agy:** log the tokens of each model call ([941d221](https://github.com/nednella/orchestrator/commit/941d2214921d0d7e6fb8ce60e80f156bdb942a6c))
* **agy:** read the plan limits of Antigravity ([ffddc1a](https://github.com/nednella/orchestrator/commit/ffddc1ab32efd75cd7340b373f251b0ffb20dc79))
* **agy:** show the level a thread's session runs at ([99b23c7](https://github.com/nednella/orchestrator/commit/99b23c7375786a86ae40d7f9280161ad07ae7adb))
* **chat:** keep the slash commands of each agent for Home ([d220887](https://github.com/nednella/orchestrator/commit/d2208871cdd5a39a482b6bf6e71bfa3db9612343))
* **chat:** say in the edit confirm when an agent cannot undo files ([c2edd9f](https://github.com/nednella/orchestrator/commit/c2edd9f25eb1f28dd9251f46cb6c6c076fd0cdc0))
* **host:** give a new agent of a thread the chat before it ([36f2788](https://github.com/nednella/orchestrator/commit/36f2788a72e216c9fcd07c2780559fe431fcd393))
* **host:** let an agent go on in a new conversation after an edit ([a4364cf](https://github.com/nednella/orchestrator/commit/a4364cf3ae056a8b7c9d9b4ae2d9402df6091e5e))
* **host:** run Antigravity over the Agent Client Protocol ([67a1e73](https://github.com/nednella/orchestrator/commit/67a1e73bbee43c5619e73b996adf940380ba8250))
* **host:** take what a thread starts with from a file ([26141d1](https://github.com/nednella/orchestrator/commit/26141d12ae2ab783ecc1f57e0979ef29b56ee4af))
* **host:** tell a resumed agent what its system prompt misses ([2e5a225](https://github.com/nednella/orchestrator/commit/2e5a2251d89e3cf50de25192139b645d9c823880))
* **issues:** check labels and actions against each agent's models ([5ee3edd](https://github.com/nednella/orchestrator/commit/5ee3edd0ec6ac59dd23f1ec2a025569181f5ec43))
* **limits:** keep the limits of each agent ([925f1f0](https://github.com/nednella/orchestrator/commit/925f1f0c87d1c21b9fa358c10b9e4df73137f5c2))
* **mcp:** answer a wait before the agent ends the call ([e730182](https://github.com/nednella/orchestrator/commit/e7301827488534896336b97225f4ff37e4474620))
* **mcp:** let an agent pick a model of any agent ([afe810a](https://github.com/nednella/orchestrator/commit/afe810ab23e68d92352298f8a878a9b0dae8fcd3))
* **menu:** offer the models of every agent ([e99ce4f](https://github.com/nednella/orchestrator/commit/e99ce4f7edc17f6671e5f11ebc53cad6cd86643a))
* **menu:** pick another model or agent in a thread ([6365171](https://github.com/nednella/orchestrator/commit/63651711ea1acf55cd1640dc3ba898a60efc72aa))
* **threads:** change the agent of a thread ([cde3ad8](https://github.com/nednella/orchestrator/commit/cde3ad81c6f94299a5d29d9fe2fb32780924a622))
* **threads:** count the tokens the chat log tells of ([fa4690c](https://github.com/nednella/orchestrator/commit/fa4690c2b11842272cc12b5b51b90f8193ad5fb6))
* **threads:** give the front end the agents with their models ([74ba4fa](https://github.com/nednella/orchestrator/commit/74ba4fa032162c6c57364aa46319d6fb9fdd2622))
* **usage:** show the limits of a plan by the models they are for ([08d3a9e](https://github.com/nednella/orchestrator/commit/08d3a9ed24d40f1b5505eb21ec7a6387bf595139))


### Bug Fixes

* **github:** read the 1Password token without gh ([71150cb](https://github.com/nednella/orchestrator/commit/71150cb9949dc1964c4b6894cdca9b528946a82f))
* **host:** count a change of access that the agent answered in time ([e5fdc8d](https://github.com/nednella/orchestrator/commit/e5fdc8dc1d2994f98c768ecb9cbc57609a790f90))
* **host:** end Antigravity's turn only once it has answered every message ([f5e9d2a](https://github.com/nednella/orchestrator/commit/f5e9d2a2dc5263d380fb9bca0b2b10205103a3c0))
* **host:** keep reading Claude's output while its input is full ([984e9fc](https://github.com/nednella/orchestrator/commit/984e9fcb0af5532595cc8ee1dddbe40efd083959))
* **host:** let a second stop end the message that the first one overtook ([4ae72b9](https://github.com/nednella/orchestrator/commit/4ae72b9615f658b854698c5f6cedf9a0e3b75a0d))
* **threads:** count a turn with the agent the thread has by then ([e7bbdad](https://github.com/nednella/orchestrator/commit/e7bbdad28007e90e825fe56d63aa7b6eeed2d06f))
* **threads:** drop a pull request update that comes as a changing thread is put to sleep ([4540725](https://github.com/nednella/orchestrator/commit/454072571a9eb5d8eb49953556779b344070f62d))
* **threads:** hold a message that comes while the thread is edited ([a92bbfd](https://github.com/nednella/orchestrator/commit/a92bbfd17d926b8a56b7ee9bcdbf52f3e9cf0199))
* **threads:** keep an effort the thread's model does not take from its agent ([06da8f9](https://github.com/nednella/orchestrator/commit/06da8f91fe9297132b747510ca988f23b0a46730))
* **threads:** wait for a thread's old host before a wake ([5703e97](https://github.com/nednella/orchestrator/commit/5703e97ffe67da909594c16f7e2d8ed99329c1c2))
* **threads:** wake on the conversation the chat log names last ([283ec6e](https://github.com/nednella/orchestrator/commit/283ec6eec10e6a299f47120e3145c335fe1a4f25))
* **usage:** say which tokens have no known price ([2fc23a1](https://github.com/nednella/orchestrator/commit/2fc23a1b3041789eb1afb2e684a6e3e012676dc7))

## [0.22.1](https://github.com/nednella/orchestrator/compare/v0.22.0...v0.22.1) (2026-12-23)


### Bug Fixes

* **github:** send a read again when its connection was lost ([6128ad6](https://github.com/nednella/orchestrator/commit/6128ad62543d46619db1b9e38a1ddf072d16d96b))
* **github:** send git to the app for every project's owners ([8e67efc](https://github.com/nednella/orchestrator/commit/8e67efc15db7cb36de82c5304f186b84aef1df6a))
* **prompts:** keep threads from getting a GitHub token themselves ([1ba8048](https://github.com/nednella/orchestrator/commit/1ba8048f3c9f52b27255f0df29ebae85dfb753b0))
* **threads:** let a worktree go whose pull request merged before a wake ([d66cfb8](https://github.com/nednella/orchestrator/commit/d66cfb89faaeab15a393e2eb3328af7be0cef7a2))

## [0.22.0](https://github.com/nednella/orchestrator/compare/v0.21.0...v0.22.0) (2026-12-22)


### Features

* **github:** add a gateway that holds the GitHub token ([a5c6de2](https://github.com/nednella/orchestrator/commit/a5c6de295acf4968fb709e3604abe6028a346847))
* **prompts:** tell threads how gh and git reach GitHub ([1cf7d89](https://github.com/nednella/orchestrator/commit/1cf7d8964c79d4e8eac6aca8e5bc2d5c0fdbaa13))
* **run:** add entries to one command's environment ([eb59f27](https://github.com/nednella/orchestrator/commit/eb59f271a7bd5430ba8bdfd0a932c0aed83d604e))
* **threads:** send gh and git to GitHub through the app ([9c97349](https://github.com/nednella/orchestrator/commit/9c9734917ae72db47e5b872a597e8ba3b9d34ad2))
* **ui:** show when GitHub is not connected, with Retry ([3c9adca](https://github.com/nednella/orchestrator/commit/3c9adca443dda161ca3a77249198d4ae7360a538))


### Bug Fixes

* **issues:** say when the token may not see the repository ([ed76b55](https://github.com/nednella/orchestrator/commit/ed76b557cc74a686b4735c85b7d7dcf10b66788d))
* **threads:** show a pull request whose checks the token cannot read ([838a465](https://github.com/nednella/orchestrator/commit/838a465d45892be6b549c43d2d9cc9dea1acc9a1))

## [0.21.0](https://github.com/nednella/orchestrator/compare/v0.20.0...v0.21.0) (2026-12-22)


### Features

* **orchestration:** let new_thread start an orchestrator ([f99012e](https://github.com/nednella/orchestrator/commit/f99012eda1df731dc7c114eb8bdd10567fb51623))

## [0.20.0](https://github.com/nednella/orchestrator/compare/v0.19.0...v0.20.0) (2026-12-22)


### Features

* **ui:** offer Opus 5.6 and Sonnet 5.6 in the model menu ([a142c4e](https://github.com/nednella/orchestrator/commit/a142c4eb77b62782d3d66d275f0d1942fedf7cf0))


### Bug Fixes

* **usage:** price Opus 5.6 and Sonnet 5.6 at their list prices ([1b8b833](https://github.com/nednella/orchestrator/commit/1b8b833ef46e94d447aadc3015af182f58fb0214))

## [0.19.0](https://github.com/nednella/orchestrator/compare/v0.18.1...v0.19.0) (2026-12-19)


### Features

* **evidence:** delete all the media a thread showed ([73e3037](https://github.com/nednella/orchestrator/commit/73e3037446546216e443f64c94758fdbb8029718))
* **orchestration:** give a parent its child's whole result and the media it showed ([ba739c9](https://github.com/nednella/orchestrator/commit/ba739c90c6f4918e9d903ae7cd77cc980df17fca))
* **ui:** show a parent its children's media, with delete ([6040f9c](https://github.com/nednella/orchestrator/commit/6040f9c52a968d8782ba12622f49f295258085b8))


### Bug Fixes

* **chat:** give the Quote pill an opaque background ([2824f61](https://github.com/nednella/orchestrator/commit/2824f61b98662f5e522b8c221d8d7c28df725f9e))

## [0.18.1](https://github.com/nednella/orchestrator/compare/v0.18.0...v0.18.1) (2026-12-17)


### Bug Fixes

* **chat:** open the chat's images over the thread details card ([dcc8406](https://github.com/nednella/orchestrator/commit/dcc8406bb5d2d161fc83f41fc7954495640bbaac))
* **chat:** show the Quote pill over the composer ([aceb341](https://github.com/nednella/orchestrator/commit/aceb3419b7f9f0d33e6affc1994cf6357109fb8c))
* **ui:** show toasts over modals ([f9ad162](https://github.com/nednella/orchestrator/commit/f9ad1626f9e0fd7f922827ae5f583d32e87fda33))

## [0.18.0](https://github.com/nednella/orchestrator/compare/v0.17.2...v0.18.0) (2026-12-17)


### Features

* **ui:** split the terminal with ⌘D and ⌥⌘D only while it has the focus ([aab25a4](https://github.com/nednella/orchestrator/commit/aab25a40aa79393843d2138772663f505debe7b8))

## [0.17.2](https://github.com/nednella/orchestrator/compare/v0.17.1...v0.17.2) (2026-12-17)


### Bug Fixes

* **threads:** count a thread's changes from the nearest fork point ([20e9cdd](https://github.com/nednella/orchestrator/commit/20e9cdd91e8b2b4a663940cbf977c3a1d1943b48))

## [0.17.1](https://github.com/nednella/orchestrator/compare/v0.17.0...v0.17.1) (2026-12-14)


### Bug Fixes

* **threads:** keep a child's worktree when it goes to sleep ([a1911c5](https://github.com/nednella/orchestrator/commit/a1911c57bf2108a4f27833cc4262665be079578e))
* **threads:** keep a worktree that a mutagen sync session uses ([34c4cb0](https://github.com/nednella/orchestrator/commit/34c4cb06561be8dead07c628f685b2982fd9eb45))
* **threads:** run the set-up command in a worktree a wake puts back ([05f2822](https://github.com/nednella/orchestrator/commit/05f2822e968bef666e459dc37309a613271793ea))

## [0.17.0](https://github.com/nednella/orchestrator/compare/v0.16.0...v0.17.0) (2026-12-11)


### Features

* **ui:** show a sidebar row's working children ([4a2b598](https://github.com/nednella/orchestrator/commit/4a2b5988242b181b7b7dceec6e2427763cdbc14f))

## [0.16.0](https://github.com/nednella/orchestrator/compare/v0.15.0...v0.16.0) (2026-12-11)


### Features

* **threads:** count a thread's descendants in its memory ([a071324](https://github.com/nednella/orchestrator/commit/a071324026337125331ca7fe37cf3fa175f4eb89))

## [0.15.0](https://github.com/nednella/orchestrator/compare/v0.14.1...v0.15.0) (2026-12-11)


### Features

* **threads:** count a thread's descendants in its cost ([7086fc9](https://github.com/nednella/orchestrator/commit/7086fc9f614f5578753124a261bfd274f4096ccc))


### Bug Fixes

* **threads:** show the cost of a thread asleep at the app's start ([043290e](https://github.com/nednella/orchestrator/commit/043290e05f87a136d2d542cd9866324dd9564f53))

## [0.14.1](https://github.com/nednella/orchestrator/compare/v0.14.0...v0.14.1) (2026-12-11)


### Bug Fixes

* **ui:** colour the orchestrator badge and drop the access from its tooltip ([d5b0911](https://github.com/nednella/orchestrator/commit/d5b0911a372ca6943fa7d929b3bd87f515073cec))

## [0.14.0](https://github.com/nednella/orchestrator/compare/v0.13.0...v0.14.0) (2026-12-11)


### Features

* **ui:** separate pinned threads in the sidebar ([94a3f4b](https://github.com/nednella/orchestrator/commit/94a3f4b0c272b991aab3311c85f4b85f7cf110ee))


### Bug Fixes

* **sidebar:** keep the Sleeping header off the list's scroll bar ([98d6007](https://github.com/nednella/orchestrator/commit/98d60073f084a55183ec1533ced9587d9320f189))

## [0.13.0](https://github.com/nednella/orchestrator/compare/v0.12.0...v0.13.0) (2026-12-10)


### Features

* **context-card:** fold the ended subagents in with the sleeping children ([1be87b2](https://github.com/nednella/orchestrator/commit/1be87b2c08dd7835a2635f4a3d142b8308bf1f66))
* **home:** start an orchestrator from Home's Orchestrate mode ([cab27b8](https://github.com/nednella/orchestrator/commit/cab27b87f6fd4fb36bc9fb8087a5eb9b94b2d53f))
* **host:** add a plan-only host that keeps Claude in plan mode ([807ad11](https://github.com/nednella/orchestrator/commit/807ad117d668e4966deb389d3b6cbf14c3724f8c))
* **threads:** start orchestrator threads that delegate up to a grant ([fef38fd](https://github.com/nednella/orchestrator/commit/fef38fde34d304120afd99f6e8fc05684827d2d8))

## [0.12.0](https://github.com/nednella/orchestrator/compare/v0.11.0...v0.12.0) (2026-12-10)


### Features

* **context-card:** count the waiting children in the Lineage heading ([7541dcf](https://github.com/nednella/orchestrator/commit/7541dcf79f0ed3c116121f87e442353527f00b2d))
* **context-card:** list a waiting child first, with its question ([b78dec5](https://github.com/nednella/orchestrator/commit/b78dec5344681b42ce84de41ec35331b589cab03))
* **context-card:** right-click a child row for its menu ([bf6e9a4](https://github.com/nednella/orchestrator/commit/bf6e9a4da2b96d8b50c9596f6c85d830ea2dd9b3))
* **context-card:** show a child's card in the chat from its menu ([a4afca1](https://github.com/nednella/orchestrator/commit/a4afca122ba14359f90a117a6205ed3b92ecd0d6))

## [0.11.0](https://github.com/nednella/orchestrator/compare/v0.10.1...v0.11.0) (2026-12-10)


### Features

* **context-card:** fold a thread's sleeping children into one row ([ac25bce](https://github.com/nednella/orchestrator/commit/ac25bceead98b32fe90bc0c9a753c8b1bdef642a))
* **threads:** drag threads into, inside and out of the pinned rows ([9aef16b](https://github.com/nednella/orchestrator/commit/9aef16bbe86c238d9fdd1ff67ae04ef38045f8af))
* **threads:** pin threads to the top of the sidebar ([6b27cb5](https://github.com/nednella/orchestrator/commit/6b27cb548d20771c4cea9c55f966154728f169b8))


### Bug Fixes

* **host:** let a message with images deny an approval ([e76c848](https://github.com/nednella/orchestrator/commit/e76c848fc1a8efd2bc19c682dba3086098f77699))

## [0.10.1](https://github.com/nednella/orchestrator/compare/v0.10.0...v0.10.1) (2026-12-10)


### Bug Fixes

* **chat:** name the child a parent's composer sends to ([ec1d4c4](https://github.com/nednella/orchestrator/commit/ec1d4c4cf1a3de73544edcf161e118f936e94f02))
* **chat:** show a child's question in the parent's chat, not above the composer ([8c80aa8](https://github.com/nednella/orchestrator/commit/8c80aa8539e305295d75a9ff461f347054c5e80f))

## [0.10.0](https://github.com/nednella/orchestrator/compare/v0.9.1...v0.10.0) (2026-12-09)


### Features

* **chat:** show the owner's messages as markdown ([a866ffa](https://github.com/nednella/orchestrator/commit/a866ffae9486d4fdc83e2b87f07683235a516eb6))


### Bug Fixes

* **layout:** keep the divider grip off the chat's scrollbar ([7699e7c](https://github.com/nednella/orchestrator/commit/7699e7ce134820f4eaf48d936556aa8b5e5b7a8e))

## [0.9.1](https://github.com/nednella/orchestrator/compare/v0.9.0...v0.9.1) (2026-12-08)


### Bug Fixes

* **chat:** send a reply to the child whose question waits above the composer ([e1daee0](https://github.com/nednella/orchestrator/commit/e1daee050191de616a915018f0c6f9b2bc35f04b))

## [0.9.0](https://github.com/nednella/orchestrator/compare/v0.8.3...v0.9.0) (2026-12-07)


### Features

* **auth:** sign in to Claude from a thread's composer ([90e6dde](https://github.com/nednella/orchestrator/commit/90e6dde2d82446296d4e11511a2a104ae163c74c))
* **chat:** mark a reply that is an API error ([95d73e3](https://github.com/nednella/orchestrator/commit/95d73e396d6a1a1f386cadfc28af259eede7aa2c))

## [0.8.3](https://github.com/nednella/orchestrator/compare/v0.8.2...v0.8.3) (2026-12-03)


### Bug Fixes

* **ui:** focus the composer when a thread opens ([af22a32](https://github.com/nednella/orchestrator/commit/af22a3204605eb4170db240c69d9d184648b2de0))

## [0.8.2](https://github.com/nednella/orchestrator/compare/v0.8.1...v0.8.2) (2026-12-03)


### Bug Fixes

* **ui:** hide the system scrollbar under code that does not scroll ([2eecbe2](https://github.com/nednella/orchestrator/commit/2eecbe273b9562f4be7a8f85f990be4baa8f71d4))

## [0.8.1](https://github.com/nednella/orchestrator/compare/v0.8.0...v0.8.1) (2026-12-01)


### Bug Fixes

* **ui:** keep the sleeping section's open state per project ([c481aae](https://github.com/nednella/orchestrator/commit/c481aae79eb226b41f4bbede6a6207503316074b))
* **ui:** never break a word in a chat table cell ([e8062a7](https://github.com/nednella/orchestrator/commit/e8062a70ccf689879a0c1365ceb107a277115048))
* **ui:** open the sidebar's sleeping section by default ([4b6ed74](https://github.com/nednella/orchestrator/commit/4b6ed74a45e25c6b7c8a55f06ae14f4fd7fc486e))

## [0.8.0](https://github.com/nednella/orchestrator/compare/v0.7.3...v0.8.0) (2026-12-01)


### Features

* **ui:** keep sleeping threads in a collapsible section at the bottom of the sidebar ([c9a23b6](https://github.com/nednella/orchestrator/commit/c9a23b6672aab45eb66858072e3f6e2e909d1f7a))


### Bug Fixes

* **ui:** animate collapsible sections when they open and close ([2066d5f](https://github.com/nednella/orchestrator/commit/2066d5fc804efcfdd973cb82cd9e3b9cffed5a84))

## [0.7.3](https://github.com/nednella/orchestrator/compare/v0.7.2...v0.7.3) (2026-12-01)


### Bug Fixes

* **browser:** keep a woken thread's agent-browser bound to its open window ([75c0305](https://github.com/nednella/orchestrator/commit/75c03058326cb953644271a5cba9d14292858629))
* **threads:** keep a child's browser window open when it sleeps after its result ([8660fb0](https://github.com/nednella/orchestrator/commit/8660fb03a9208abde7477aa8dc487956098d6e08)), closes [#42](https://github.com/nednella/orchestrator/issues/42)
* **ui:** keep the chat minimap under popups and overlays ([47df3cf](https://github.com/nednella/orchestrator/commit/47df3cf84b66580b6d994715263ee84d099220e3))
* **ui:** open or close a thread from a click anywhere on its row ([128cc0a](https://github.com/nednella/orchestrator/commit/128cc0a00f75ae3b2484327e624334140ab10aab))
* **ui:** show a clicked project tile as current before the switch ends ([eb48f02](https://github.com/nednella/orchestrator/commit/eb48f022cfd97ae4b6591af111d3e9d12eda01be))
* **ui:** toggle a thread on every click of its row, however fast ([7e7906a](https://github.com/nednella/orchestrator/commit/7e7906a6665b0aab81fa3db02b831e82efab07bb))


### Performance Improvements

* **projects:** look up every project's repo when the app starts, so a switch does not wait on gh ([54f50e1](https://github.com/nednella/orchestrator/commit/54f50e1a0316ca50ea5a03f35dc87edfd9c97290))

## [0.7.2](https://github.com/nednella/orchestrator/compare/v0.7.1...v0.7.2) (2026-11-30)


### Bug Fixes

* **ui:** dim the project tiles that are not selected in the rail ([e04fdc1](https://github.com/nednella/orchestrator/commit/e04fdc1110074bc0cf6b54a43b987d7c062ce243))

## [0.7.1](https://github.com/nednella/orchestrator/compare/v0.7.0...v0.7.1) (2026-11-30)


### Bug Fixes

* **issues:** show an issue's actions on its title line, so hover keeps the row's height ([b000208](https://github.com/nednella/orchestrator/commit/b000208b6a968115f2cbd9a2aee4fb47e645f917))
* **issues:** show only the first action as a button on an issue row ([99f0ab9](https://github.com/nednella/orchestrator/commit/99f0ab9c993f4b6614616ceb8a8ce82969dc7e3f))
* **ui:** keep each project's composer images across a project switch ([08471f1](https://github.com/nednella/orchestrator/commit/08471f1ffb704f4552a14f7af663f983ccb252e6))

## [0.7.0](https://github.com/nednella/orchestrator/compare/v0.6.0...v0.7.0) (2026-11-30)


### Features

* **orchestration:** give threads a branch tool to name their temporary branch ([2ac0ac5](https://github.com/nednella/orchestrator/commit/2ac0ac596b4b9cd885030641e1bf7f5c70c8efba))
* **threads:** delete a thread's empty branch with its worktree ([1a47f61](https://github.com/nednella/orchestrator/commit/1a47f61005ac8a70922e1f456a96d6e74d48b94c))
* **threads:** delete an empty branch whose worktree went before the delete ([89bc7ec](https://github.com/nednella/orchestrator/commit/89bc7ec57fc17dc2c264173512766cf14fc3f66c))
* **threads:** log each empty branch a delete removes ([e88b8e9](https://github.com/nednella/orchestrator/commit/e88b8e9f8e8be5d8f93ef82eed4d41e04abcb638))
* **threads:** record whether a start made its worktree's branch ([229b4b8](https://github.com/nednella/orchestrator/commit/229b4b88b0c6b2f9d43b9b42ccdf83b020fdb3ea))
* **threads:** rename a thread's own new branch ([320873e](https://github.com/nednella/orchestrator/commit/320873edbbd1aee4cc4f62092399e8f9b9ec2e46))
* **threads:** start an owner's thread on a temporary branch ([8b0d579](https://github.com/nednella/orchestrator/commit/8b0d5795673b32a23c2c3e45d5791e40af45b1e2))


### Bug Fixes

* **prompts:** tell a thread to rename its temporary branch, not make its own ([11d080c](https://github.com/nednella/orchestrator/commit/11d080c7158ce377493e5cdc41b04453ca0d0deb))
* **threads:** a retry keeps the branch its first try cut as its own ([4711907](https://github.com/nednella/orchestrator/commit/47119073b88b0f1056040b845454774eb02d1181))
* **threads:** a tracked branch is not one the start cut ([d49eedc](https://github.com/nednella/orchestrator/commit/d49eedc2101a2ec6af4e355e785cca16ff1a1a64))
* **threads:** name an empty branch that goes with the worktree on the delete's box ([fbf03ef](https://github.com/nednella/orchestrator/commit/fbf03ef549fae804dde82b955e5c3192fb796afd))
* **threads:** rename a branch back when its new name cannot be recorded ([522d305](https://github.com/nednella/orchestrator/commit/522d3059d1ce6bd30509bf622803ab74616864bf))
* **threads:** say a branch goes in the delete's plan only when it is the thread's ([34b4ad6](https://github.com/nednella/orchestrator/commit/34b4ad60ab6a33e1d0b2a0bf1ca5ccdb65d02834))

## [0.6.0](https://github.com/nednella/orchestrator/compare/v0.5.0...v0.6.0) (2026-11-29)


### Features

* **frontend:** show a thread's cost, tokens and memory as a table in its hover card ([5e0c4d8](https://github.com/nednella/orchestrator/commit/5e0c4d8072cea031a9bb8b05620f59f79990afeb))
* **frontend:** show each thread's cost in its sidebar row ([eb8fb1e](https://github.com/nednella/orchestrator/commit/eb8fb1ec14235d1776de1687b55a9d6783ce6e4b))
* **frontend:** show the model above the branch in the hover card ([aac1a89](https://github.com/nednella/orchestrator/commit/aac1a89295fc42a21262e911b12ea2a4008275c1))


### Bug Fixes

* **ui:** keep the light on the current project's tile ([b4421b2](https://github.com/nednella/orchestrator/commit/b4421b27b1eaa56a05336ccde75ab02e327ee5aa))

## [0.5.0](https://github.com/nednella/orchestrator/compare/v0.4.0...v0.5.0) (2026-11-29)


### Features

* **desktop:** show the app's version beside its name in the sidebar ([b50204d](https://github.com/nednella/orchestrator/commit/b50204d80033f7494e1cfab680f81fd13922ffb6))
* **frontend:** open News expanded from the bottom bar ([55e7d46](https://github.com/nednella/orchestrator/commit/55e7d468fda23640930a33b597d2901ff5ea66fa))
* **settings:** show the app's version and updates in About ([67b7567](https://github.com/nednella/orchestrator/commit/67b7567299048e9e806a1af8d595d29b7880fbe1))


### Bug Fixes

* **desktop:** drop the close button from the open thread's row ([0941371](https://github.com/nednella/orchestrator/commit/0941371666cc43b8064431fac492348c25341af1))

## [0.4.0](https://github.com/nednella/orchestrator/compare/v0.3.0...v0.4.0) (2026-11-29)


### Features

* **chat:** draw a turn's steps as a rail of thoughts ([40841e7](https://github.com/nednella/orchestrator/commit/40841e7b499a00aebd871c22fb1c90e758d1e924))
* **context-card:** show each child's step, PR and changes ([9feef67](https://github.com/nednella/orchestrator/commit/9feef67b902be32eab56df7229cf9a037c700305))
* **projects:** forget a project and delete its threads ([d88779f](https://github.com/nednella/orchestrator/commit/d88779fe861b23a6e14f84eeaed9e778179a9124))
* **prompts:** tell a thread it owns one branch and one pull request ([a2b661c](https://github.com/nednella/orchestrator/commit/a2b661ca80ad31c7e4f119e371070e0b9504baef))
* **pulls:** list the pull requests as links to GitHub ([248bbdd](https://github.com/nednella/orchestrator/commit/248bbdd966e059972d037595863b9be9370001e3))
* **threads:** count a child's changes from the commit it started at ([fc1a47d](https://github.com/nednella/orchestrator/commit/fc1a47dc5694674551f0bf4ab786df33ca3f772b))
* **threads:** send one built-in message for a PR's news ([2201d9e](https://github.com/nednella/orchestrator/commit/2201d9e76f36f4f2f1240a6a5c9df18e98d7d598))
* **ui:** forget a project from the rail ([e871af5](https://github.com/nednella/orchestrator/commit/e871af530f0310d00174eb2bba6b4a62a8809dd7))
* **ui:** open News from the sidebar's bottom bar ([c90da2e](https://github.com/nednella/orchestrator/commit/c90da2e981dfd8ce243d2ec127551659d3532706))


### Bug Fixes

* **context-card:** open the thread's PR on GitHub ([0bb6982](https://github.com/nednella/orchestrator/commit/0bb6982fb1e391d9dbfa8e027781d202ed6e48ba))
* **threads:** forget a side chat before the thread it forks ([a637690](https://github.com/nednella/orchestrator/commit/a6376906b13840102dfc72ca9e2b3070f334d62c))
* **threads:** pick the next project once when a forget begins ([3bce68c](https://github.com/nednella/orchestrator/commit/3bce68ccc2910c3ecfc389082541d9128ee698de))
* **threads:** refuse a start in a project a forget has ended for ([00ec195](https://github.com/nednella/orchestrator/commit/00ec195b766b245ea36a7899e7242fe37a0d877b))
* **threads:** take a project off the rail only once its forget begins ([0eea93c](https://github.com/nednella/orchestrator/commit/0eea93cf99a7963c849d9a78b0e6e9231196236a))
* **ui:** drop what is stored under a forgotten project's name ([a22804e](https://github.com/nednella/orchestrator/commit/a22804ee38b43124aaf06ab20cd40f7d947c248c))
* **ui:** keep a forgotten project's thread state until each delete is done ([4fd4bd2](https://github.com/nednella/orchestrator/commit/4fd4bd262d1a1a49d57ad3a4725d874648048ea2))
* **ui:** leave a forgotten project's side chats to the mock's own drop ([a5373e8](https://github.com/nednella/orchestrator/commit/a5373e85c1c40adc36b7a0ba51393111625c690f))
* **ui:** stay in the current project when another one is forgotten ([0edac77](https://github.com/nednella/orchestrator/commit/0edac77815bcef7556f3dce3556db0cbd2f7046d))

## [0.3.0](https://github.com/nednella/orchestrator/compare/v0.2.0...v0.3.0) (2026-11-29)


### Features

* **threads:** say in the delete confirm why a worktree must stay ([dbb2c8a](https://github.com/nednella/orchestrator/commit/dbb2c8af974fd6d438bd4a9c963409b395ced23a))


### Bug Fixes

* **threads:** refuse a clean-up for local changes before fetching origin ([b0d0be7](https://github.com/nednella/orchestrator/commit/b0d0be71799c502e07d734a0bf7a8d4774486c93))
* **ui:** keep a thread's attached images when another thread is shown ([5d53829](https://github.com/nednella/orchestrator/commit/5d53829a605c8c71f4a9f5000f496920fa5a0fbb))

## [0.2.0](https://github.com/nednella/orchestrator/compare/v0.1.0...v0.2.0) (2026-11-29)


### Features

* **config:** always send a thread's message at once ([1cf3a40](https://github.com/nednella/orchestrator/commit/1cf3a409c17ad83adef4fdee0603e6b3d6a5ecae))
* **config:** give each project a stored colour ([9b21830](https://github.com/nednella/orchestrator/commit/9b218308676555b09bd72124417173cbf548dabc))
* **threads:** send images with a new thread's first message from Home ([3928404](https://github.com/nednella/orchestrator/commit/3928404bc67e126682ef3af3aa32b18c7f62d8bc))
* **ui:** change a project's colour from its menu ([dc8f662](https://github.com/nednella/orchestrator/commit/dc8f662508e6ae8681d84d825da42cbed842b603))
* **ui:** colour project tiles from the colour the config stores ([ec7a2f6](https://github.com/nednella/orchestrator/commit/ec7a2f6f052742431b8d3e9e1711fadcf22398b9))
* **ui:** fold an answered question into one line that opens ([b82ab87](https://github.com/nednella/orchestrator/commit/b82ab8781cd1d7aa90c17d3be659d713a10925b6))
* **ui:** label project tiles with the first and last letters of the name ([65b3f1f](https://github.com/nednella/orchestrator/commit/65b3f1f15b367359f09de966ac0f918134efd372))
* **ui:** show a working light on project tiles ([85dddc3](https://github.com/nednella/orchestrator/commit/85dddc33b9b202990e949f6ec1d4a9f6670a2e54))
* **ui:** show how long the thinking row has run ([b2c7306](https://github.com/nednella/orchestrator/commit/b2c73069e14e59112c54e904acb49beb0066fbd3))
* **ui:** show the media an agent files as a card in its chat ([41cc2e9](https://github.com/nednella/orchestrator/commit/41cc2e9daa3933529ba3c9e2f8d0cb6604916d0e))
* **ui:** show thread counts on a project tile's hover card ([61dd031](https://github.com/nednella/orchestrator/commit/61dd031a220682e5d2bbf1132cba5b7a8c92217e))


### Bug Fixes

* **host:** keep a queued message when Send now comes after the turn ended ([e6b169f](https://github.com/nednella/orchestrator/commit/e6b169f9165a3f2ce10117af3c018bdab19ef0bc))
* **threads:** refuse a delete before its confirm while a child runs ([53a91dc](https://github.com/nednella/orchestrator/commit/53a91dc2a5e918e52d4e065d7905b0c254b0f3ee))
* **ui:** hold the stop while a Send now's messages wait for Claude ([7b6448b](https://github.com/nednella/orchestrator/commit/7b6448bdad107c501685b761f753aac225838c93))
* **ui:** show a question preview that is bare html as a page ([1a44c08](https://github.com/nednella/orchestrator/commit/1a44c08bf2226a8a9e6e29fd5457e8e53889a676))
* **ui:** show a Send now's messages as sent until Claude takes them in ([36812f7](https://github.com/nednella/orchestrator/commit/36812f7c8c25e78174b0e0f912f58e9cdd6097ac))

## 0.1.0 (2026-11-28)


### Features

* **agent:** start Claude with fast mode and ultracode ([fcf9634](https://github.com/nednella/orchestrator/commit/fcf9634c0cf0aca0484da7f519059be4e305bef4))
* **chat:** attach side chats to a message ([9f18b45](https://github.com/nednella/orchestrator/commit/9f18b45d30ef5f6a574dc75f5c6b0f1bb0bb6d89))
* **chat:** check the paths a message names and read a file outside the folder ([4da4c1a](https://github.com/nednella/orchestrator/commit/4da4c1a87b9f79015d69b517aa625aac2804e48c))
* **chat:** keep why Claude runs without fast mode ([1cf2a92](https://github.com/nednella/orchestrator/commit/1cf2a9220ab1722c8b0328deff2aa833f035b5b0))
* **chat:** read a question preview's image from the thread's own folders ([503134a](https://github.com/nednella/orchestrator/commit/503134a3a35145844e28d1146de96e6d9da1d078))
* **chat:** read any file and list the tree of a thread's or project's folder ([c830c17](https://github.com/nednella/orchestrator/commit/c830c17cbed35029721c7fbd3cedca80fe0bdf85))
* **desktop:** accept the new theme halves and colour the window to match ([3a7b83e](https://github.com/nednella/orchestrator/commit/3a7b83efe079651f3273bc8a176c9b18233362e8))
* **desktop:** add dock icons for the Midnight and Umber light and Linen dark themes ([1fd1f54](https://github.com/nednella/orchestrator/commit/1fd1f543eccc313e08d6c4a481b6109c11d20cac))
* **desktop:** add dock icons for the Upscope theme ([ea72cfc](https://github.com/nednella/orchestrator/commit/ea72cfc75c53fbfa53048875465deaf4908b4291))
* **host:** change Claude's settings in a running thread ([8873b89](https://github.com/nednella/orchestrator/commit/8873b89910c039b61eac04431512cf33d687e85e))
* **projects:** create a project from a name, list folders and add a folder that is not there yet ([57d61b9](https://github.com/nednella/orchestrator/commit/57d61b93dbcc866e10001258b966115fded2ac03))
* **prompts:** tell threads to ask design choices in the thread with previews ([666bddd](https://github.com/nednella/orchestrator/commit/666bddd75388fc89b07e1a5decfe047519e60ed6))
* **sessions:** change fast mode and effort of a running thread ([fb5ee4f](https://github.com/nednella/orchestrator/commit/fb5ee4fd3509d7a2eac757f51566a8415eef985a))
* **sessions:** close the idle shells of a worktree a clean-up or a delete removes ([dc8047d](https://github.com/nednella/orchestrator/commit/dc8047dc0a775d746de3ca06552de21095844545))
* **sessions:** keep fast mode and ultracode with a thread ([32c6692](https://github.com/nednella/orchestrator/commit/32c669214e50a82358b3ed1cb7539323f44bab12))
* **sessions:** list labels, creation time and asked reviewers of open pull requests, and the viewer's login ([b1a201a](https://github.com/nednella/orchestrator/commit/b1a201a51bdcaa78a4ed6739be56b9174a3db452))
* **sessions:** open any file of a folder in the editor, and the project's folder with no thread ([74b1fbf](https://github.com/nednella/orchestrator/commit/74b1fbf8bfbafe033a9cb09edcc748d4c1f2deda))
* **sessions:** start side chats as forks of a thread ([3d380a2](https://github.com/nednella/orchestrator/commit/3d380a23918d0c7af4b8c4ec074cc85bc4105f99))
* **settings:** add projects_dir, the folder new projects are made in ([6372f49](https://github.com/nednella/orchestrator/commit/6372f496a98bf3dea84108c9f1806246bcd7d885))
* show the shown theme's icon in the dock ([2c43d70](https://github.com/nednella/orchestrator/commit/2c43d70b3d602f7b8436ab0d8abc11fa9fd9d83e))
* **threads:** bring a start the app's quit cut short back as a failed start ([f43e8d0](https://github.com/nednella/orchestrator/commit/f43e8d0366b645418014e8bc07f3bbdadde2af59))
* **threads:** count a thread's agent-browser daemon in its memory ([a24334f](https://github.com/nednella/orchestrator/commit/a24334f79baf8e9d8507b6a4db34e4b0a81ed15d))
* **threads:** count a thread's processes that left its pane ([86060a6](https://github.com/nednella/orchestrator/commit/86060a623ab40f5286f816115efc354d1cb94bf3))
* **threads:** count the lines a thread changes against origin's default branch ([1e95b65](https://github.com/nednella/orchestrator/commit/1e95b65283469f40af856f8e89bf5bd565e28a66))
* **threads:** give each thread the time its working stretch began ([8651c04](https://github.com/nednella/orchestrator/commit/8651c041d4bd90ff179e8d024905d5e190bf30e2))
* **threads:** hold messages sent while a thread starts ([8f47aec](https://github.com/nednella/orchestrator/commit/8f47aec35d10cf5aa4e6c2814e6ef025599771ae))
* **threads:** list a new thread at once and start it after ([b636e94](https://github.com/nednella/orchestrator/commit/b636e94bbf5b92f00d8af4d891ab98f34a4826c4))
* **threads:** open a file at a line and reveal a path in Finder ([2707bc3](https://github.com/nednella/orchestrator/commit/2707bc3174ccc6eef7818aeb6bcfc9391e212225))
* **threads:** start a thread before the network and its set-up command ([0c06570](https://github.com/nednella/orchestrator/commit/0c0657035f15e1099b754d9e44dd0525a59dbf71))
* **threads:** start an issue branch from the local main when origin cannot be reached ([22e8bdd](https://github.com/nednella/orchestrator/commit/22e8bddd457d3da8c50176dd790f2b02066fc256))
* **threads:** stop a start that is under way ([39b2c78](https://github.com/nednella/orchestrator/commit/39b2c786231dbf4c7adc4786e28329e2c8076c05))
* **threads:** take a deleted thread off the list at once ([a31201d](https://github.com/nednella/orchestrator/commit/a31201d3a4c676a9fc4d683dddf07aaef4760c2c))
* **threads:** tell a delete's end and name its project ([5a1eed5](https://github.com/nednella/orchestrator/commit/5a1eed5132ad06274655600ec48ac3b501106095))
* **ui:** add a light half to Midnight and Umber and a dark half to Linen ([7bc6419](https://github.com/nednella/orchestrator/commit/7bc6419626aa241458f046c96e2ce6dc036d61ce))
* **ui:** add a reset to default button to a settings row ([88ef04a](https://github.com/nednella/orchestrator/commit/88ef04aa51d04523b789b04bd96b21e413f98bf3))
* **ui:** add a side chat to the thread's next message ([d0db4e2](https://github.com/nednella/orchestrator/commit/d0db4e2de7096722178a52ca06980a862402afd8))
* **ui:** add a Terminal button to the sidebar's bottom bar ([abadfc8](https://github.com/nednella/orchestrator/commit/abadfc8a68c759a14a27d7f76346089caf33fade))
* **ui:** add an app icon for each theme ([97b0746](https://github.com/nednella/orchestrator/commit/97b074601f08b774946430d33e0de350c761b5fc))
* **ui:** add colour maths for the accent wheel ([f3b1de9](https://github.com/nednella/orchestrator/commit/f3b1de930ed634981934d75db76b3853440ec451))
* **ui:** add digest flag to the mock for the empty and failed News ([5d17ee6](https://github.com/nednella/orchestrator/commit/5d17ee6bc88cea0d513dc9e886edc83462797ad1))
* **ui:** add link, chip ink and code surface tokens to every theme ([33e4a26](https://github.com/nednella/orchestrator/commit/33e4a260075a70b5a4a63b17b3b43ea0b52b3c58))
* **ui:** add number shortcuts that pick a model in the open menu ([d7387f7](https://github.com/nednella/orchestrator/commit/d7387f7150553b39c0b9a8cc4e860314fca3f5c9))
* **ui:** add switch, select, settings row and section controls ([74ca8d9](https://github.com/nednella/orchestrator/commit/74ca8d947407082683d4c13d4981cbdf2475f7ce))
* **ui:** add the file chip calls to the api and the mock ([1448afe](https://github.com/nednella/orchestrator/commit/1448afe95fb9d2493c747217f32e1ca102548447))
* **ui:** add the midnight, umber and linen themes ([bba0c80](https://github.com/nednella/orchestrator/commit/bba0c809c7bff85062a509086e53100cec25c41b))
* **ui:** add the model menu's lists, favourites and effort rules ([654078b](https://github.com/nednella/orchestrator/commit/654078bc5ba9160ef20a80a59f41d82cb009002f))
* **ui:** add the Upscope theme with a light and a dark half ([5494e35](https://github.com/nednella/orchestrator/commit/5494e35f75c14f90b57343a6f3982c28e80506bf))
* **ui:** ask each question as a step with tiles that show their previews ([311a948](https://github.com/nednella/orchestrator/commit/311a948aa4139a79ddd2696ff05dafe2bb9f8a57))
* **ui:** choose a setting from a popup list, not the native select ([501035c](https://github.com/nednella/orchestrator/commit/501035cb30908cdb157ffa551ba10e939642ef76))
* **ui:** close the open file in the Files view ([719c66d](https://github.com/nednella/orchestrator/commit/719c66d039d711b3be2b052c68c7795f12e0506b))
* **ui:** draw the switch with a focus ring, a press stretch and a dimmed disabled state ([c308284](https://github.com/nednella/orchestrator/commit/c30828402c963dd599d2dac15c38335d3e663e68))
* **ui:** draw the thread card borders at 1.5 px ([dac3558](https://github.com/nednella/orchestrator/commit/dac3558179bbbe9e78e0c3b26467fd614de2e464))
* **ui:** fade and slide a toast out when it goes ([5091e1e](https://github.com/nednella/orchestrator/commit/5091e1e6b18ab98ab309d06bb26e4f2bac471525))
* **ui:** give both side panels a least width of 300 px ([141ba1a](https://github.com/nednella/orchestrator/commit/141ba1a80351857f4607cfbffc41baebd06733ac))
* **ui:** give both side panels a least width of 360 px ([4942f3b](https://github.com/nednella/orchestrator/commit/4942f3beaff880439f2ef39d38053ec972e350e3))
* **ui:** give modals a solid dialog frame and quiet keycaps ([2d46581](https://github.com/nednella/orchestrator/commit/2d4658158cca84df4a34b46184133916fa223f12))
* **ui:** give News a compact layout at the panel's width ([5a25421](https://github.com/nednella/orchestrator/commit/5a2542150f0e880004ceeb437485e1b27d5141fa))
* **ui:** hear a refused delete after the row has gone ([386be3a](https://github.com/nednella/orchestrator/commit/386be3ac50cbc493c01f8ace9885a119bcb1ef7f))
* **ui:** keep a folder mark at the end of the machine row ([557d3c2](https://github.com/nednella/orchestrator/commit/557d3c26c0466151c1800ae95a442807981c25ad))
* **ui:** keep a needs attention toast until it is acted on ([545ffb0](https://github.com/nednella/orchestrator/commit/545ffb0a4a20a2ec6ce92c8836e9d3624adc4cbb))
* **ui:** keep the dock icon on the shown theme ([bba347c](https://github.com/nednella/orchestrator/commit/bba347c90478e17d00d2df764b23076838aebb52))
* **ui:** keep the selected thread card's ring when the sidebar has no focus ([39a5166](https://github.com/nednella/orchestrator/commit/39a51667e53e8cd13806724033904a53c9d4cf25))
* **ui:** lay out the settings in the panels and sections of the reference ([06ab8d1](https://github.com/nednella/orchestrator/commit/06ab8d17667dc083698d6d083d7ff9502676bd2f))
* **ui:** let Stop cancel a start that is under way ([3c87c9e](https://github.com/nednella/orchestrator/commit/3c87c9e3b1a2159436960b7e24788192a859318c))
* **ui:** let the owner pick an accent color for each appearance ([1ad72b6](https://github.com/nednella/orchestrator/commit/1ad72b6cc0ddd8f294945214b758c8dc13dd9fa0))
* **ui:** line the right panel's header buttons up with the top bar's ([218c5c7](https://github.com/nednella/orchestrator/commit/218c5c72a3f21ae462382f68fa3fa94517cf5ff8))
* **ui:** list a thread's side chats on its context card ([4a783d3](https://github.com/nednella/orchestrator/commit/4a783d38d3d14813a3be20b01b912a0cfa3dee29))
* **ui:** make the terminal shortcut a toggle again ([4e4a17b](https://github.com/nednella/orchestrator/commit/4e4a17bc35eb49f232d730b345c19d9124549599))
* **ui:** make the wordmark's full stop larger and bolder ([d9d12b9](https://github.com/nednella/orchestrator/commit/d9d12b90f7344e863720e025c635056c0265d68b))
* **ui:** mark issue type, pull request and checks with lucide icons ([c756b20](https://github.com/nednella/orchestrator/commit/c756b2032865923477ff57f3c34295cfd04aa9b6))
* **ui:** mark the chosen accent with one ring ([86e9316](https://github.com/nednella/orchestrator/commit/86e9316f91386715654c35cfc253d01237001a4e))
* **ui:** move News into the right panel ([3f768b0](https://github.com/nednella/orchestrator/commit/3f768b0614963aba866e6cef5fb896ee068fc3d3))
* **ui:** move terminal and news out of the bottom bar ([cabbbd0](https://github.com/nednella/orchestrator/commit/cabbbd0c9e1c7ec6c1dedaa4be05a902b6140009))
* **ui:** move the data folder to its own Storage settings page ([29dc849](https://github.com/nednella/orchestrator/commit/29dc849ecb372e63c83d27b5e5d17b98b57b3530))
* **ui:** move the thread details button to the thread's column beside the right panel ([ce7752c](https://github.com/nednella/orchestrator/commit/ce7752c718f2b31cd7ad0489bb238821433aa7fc))
* **ui:** name the thread and say what went in clean-up, warning and attention toasts ([cb5bb76](https://github.com/nednella/orchestrator/commit/cb5bb76fe472b93c9db4e08c5fab9f59da01fb77))
* **ui:** open a file in the Files view at a line, or read one outside the folder ([9f90edd](https://github.com/nednella/orchestrator/commit/9f90edd96f831bbc28326f9ea503a5e98cf3b06b))
* **ui:** open a folder of the file's path in the tree from its crumb ([c7bd2f2](https://github.com/nednella/orchestrator/commit/c7bd2f23268d1adf2e958ac9d4961bd2dda8684b))
* **ui:** open or create a project from one popup ([5d523ed](https://github.com/nednella/orchestrator/commit/5d523ed29d38521f70a66ec510898ffa3ce1dbe5))
* **ui:** open side chats in the right panel ([b18c1df](https://github.com/nednella/orchestrator/commit/b18c1df593bc1e92ed1abeec4b08f799f75e11f9))
* **ui:** open the pull request from the clean-up toast ([2347ada](https://github.com/nednella/orchestrator/commit/2347ada87108f870eb1960ed1c9af249b692f386))
* **ui:** open what's new on the first start of a version ([cbc774d](https://github.com/nednella/orchestrator/commit/cbc774d8b186a34d0f0248c13442d19dec8b14b8))
* **ui:** pick a custom accent on an in-app colour wheel ([661a1bc](https://github.com/nednella/orchestrator/commit/661a1bc369718744d9d4d48d57060fb98f3f260b))
* **ui:** pick a theme for each appearance from its card ([85507e4](https://github.com/nednella/orchestrator/commit/85507e40a04bae8c6e9b3c042d5ba316d4b7efe6))
* **ui:** pick fast mode and ultracode in the model menu ([a6c687f](https://github.com/nednella/orchestrator/commit/a6c687fefcf68f7d89d9c576b94570065a092172))
* **ui:** pick the colour scheme from tiles and the dark theme from cards ([3a1e222](https://github.com/nednella/orchestrator/commit/3a1e222eb64c6c2572da89936234c26b79661293))
* **ui:** put Appearance under a General heading in settings ([8982523](https://github.com/nednella/orchestrator/commit/89825235b4d6010209d9083f4bf566c0f5e759ef))
* **ui:** quiet the shared empty and error notice ([3d55fe0](https://github.com/nednella/orchestrator/commit/3d55fe0d9dcd4a82b8b2a22dd45dc9a4a18b34ee))
* **ui:** read a thread's changes against origin's default branch ([71b14e8](https://github.com/nednella/orchestrator/commit/71b14e81d327b49fb904d1c1f30e631eb47f5200))
* **ui:** rebuild the model menu with a provider rail, search, favourites and a footer ([8a79ebd](https://github.com/nednella/orchestrator/commit/8a79ebddd44d7de6bdd8e5c19928a05525ee2993))
* **ui:** rebuild the right panel's list in groups, rename Evidence to Media, drop Agents and Servers ([3d512a0](https://github.com/nednella/orchestrator/commit/3d512a0a66ff1cd5825ab3865108de73effde949))
* **ui:** recognise the file paths a chat message names ([6aff801](https://github.com/nednella/orchestrator/commit/6aff80154d7b7ec2b0066aa6542ab8c95ecf7117))
* **ui:** remove the Statistics view and its button ([7517ecb](https://github.com/nednella/orchestrator/commit/7517ecb453268d2c5ebda031e0f9a2f3c7aabd7e))
* **ui:** remove the Violet theme ([ca8bee4](https://github.com/nednella/orchestrator/commit/ca8bee496a1d978560b92aa2ded4bfdd06f416ea))
* **ui:** restyle chat prose: links, inline code, headings, lists, quotes and tables ([1beca15](https://github.com/nednella/orchestrator/commit/1beca15288aee4652d15df913467c4d18430e7c0))
* **ui:** restyle notes as flat cards with lucide icons ([313e609](https://github.com/nednella/orchestrator/commit/313e6097d8764dc4cb7bdfe39e63daa78462f88c))
* **ui:** restyle the browser view with lucide icons and plain headings ([1f7f30a](https://github.com/nednella/orchestrator/commit/1f7f30aab9f7b2584fea49522b33a1f0f6825acf))
* **ui:** restyle the image viewers with lucide icons and a floating control bar ([d144433](https://github.com/nednella/orchestrator/commit/d144433b31e145ced87cf56c6cc9932aa519dd90))
* **ui:** restyle the issue reader with lucide icons, plain labels and comment cards ([6d326fa](https://github.com/nednella/orchestrator/commit/6d326fa8bc65496eee511ab242259478491d1541))
* **ui:** restyle the media list to the new cards and quiet toolbar ([ce5372d](https://github.com/nednella/orchestrator/commit/ce5372db278866bb6772ddebf708f4a7780b1289))
* **ui:** restyle the pull request card ([cfe1a89](https://github.com/nednella/orchestrator/commit/cfe1a89154392f14623c6447ac7b74285f1e5969))
* **ui:** restyle the shortcuts sheet ([e60014d](https://github.com/nednella/orchestrator/commit/e60014dd135e8a918fbfe9bb63a55a584b24af09))
* **ui:** restyle the What's new dialog ([9bfaf63](https://github.com/nednella/orchestrator/commit/9bfaf63dfd4bd81364fcc63040e6d610c43455e8))
* **ui:** run the right panel's column from the top of the window ([776d1af](https://github.com/nednella/orchestrator/commit/776d1aff2e99b63cabab193d842baf4c77ab7560))
* **ui:** say why a fast thread runs at normal speed ([2467cbf](https://github.com/nednella/orchestrator/commit/2467cbf4e04eeb83db181249f5b01c152bab1de4))
* **ui:** set a chat code block on its own surface with a border ([ca2f14e](https://github.com/nednella/orchestrator/commit/ca2f14e08f386d526ecd7f848d1a3a83e8f613ef))
* **ui:** set the app name in a rounded face with a full stop in the theme's accent ([b23c506](https://github.com/nednella/orchestrator/commit/b23c506feca912101d2a41253abd21c391483af4))
* **ui:** set the projects folder in the general settings ([c26c77c](https://github.com/nednella/orchestrator/commit/c26c77cc2ed6a6c2d507a55ac703f91151f23fef))
* **ui:** share one action bar between the issue and pull request lists ([d57cc66](https://github.com/nednella/orchestrator/commit/d57cc6658f18afe4cfd25f3824342ec1fed96c4f))
* **ui:** show a file chip as a coloured label with an icon ([70c358e](https://github.com/nednella/orchestrator/commit/70c358eb6732216f2fb8111ae2dcabbab20f7d2e))
* **ui:** show a lost network as a toast, not a screen ([91fd4e6](https://github.com/nednella/orchestrator/commit/91fd4e62a0fde97e1ec3adc03bf52c6763a118cd))
* **ui:** show a note the app wrote into a thread's chat as a notice ([dc7c876](https://github.com/nednella/orchestrator/commit/dc7c876dea7569cf556ade9157497b1fe6ff38bc))
* **ui:** show a red wifi-off icon in the top bar while the network is down ([f24f972](https://github.com/nednella/orchestrator/commit/f24f9720cb0f3983636860cb4d060da00c48cfad))
* **ui:** show a thread that starts as a normal chat ([7d56a60](https://github.com/nednella/orchestrator/commit/7d56a6029eb951f0e5254957946d25d6fa2ec691))
* **ui:** show a thread that starts in its own chat ([3ead554](https://github.com/nednella/orchestrator/commit/3ead554ec007d218892ed4e928db34dcaed2fe00))
* **ui:** show a thread's changes against origin in its context card ([7e061c1](https://github.com/nednella/orchestrator/commit/7e061c1165f4396ee5c638b5885994c72f60fa84))
* **ui:** show a thread's memory on the machine line of its hover card ([f91a298](https://github.com/nednella/orchestrator/commit/f91a2984ffe15f9f8589bb89a1353e0515c17cc5))
* **ui:** show a thread's set-up command in its chat ([128200c](https://github.com/nednella/orchestrator/commit/128200c75c0b939c542af468345fae738e7e6557))
* **ui:** show an html block of a question preview in a sandboxed frame ([8153158](https://github.com/nednella/orchestrator/commit/8153158662d37f98c8094a61cb39d487c0cbdf49))
* **ui:** show each thread's memory in its row ([20828d7](https://github.com/nednella/orchestrator/commit/20828d789f6a1979716c07af4e1f283f7f0dd851))
* **ui:** show how long a thread has worked on its card ([a55f913](https://github.com/nednella/orchestrator/commit/a55f91365bd491892cdce77dfe66ca771049d910))
* **ui:** show issue section headers in sentence case with a lucide chevron ([a8bf018](https://github.com/nednella/orchestrator/commit/a8bf0182ddcd68f5a39cbd367db0c7650bba009b))
* **ui:** show issues as rounded rows with the number beside the title ([509ca91](https://github.com/nednella/orchestrator/commit/509ca915688fa30c6f572fe4289f18521970d6a6))
* **ui:** show relative images and coloured code in rendered markdown ([7c1ca06](https://github.com/nednella/orchestrator/commit/7c1ca062c42b1c616eb9fb766ba2cf2753946119))
* **ui:** show the files a reply names as chips ([9aebdb5](https://github.com/nednella/orchestrator/commit/9aebdb5ec45551f65e1f113f3f3b4bf529b506a5))
* **ui:** show the files named in a fold's text as chips ([a4aaaaa](https://github.com/nednella/orchestrator/commit/a4aaaaa68ccdd165c14e40425fe23404873bdde0))
* **ui:** show the Files view as a file browser with a tree and a code view ([1090928](https://github.com/nednella/orchestrator/commit/1090928841f3d38237c7be63467ad67db579c54c))
* **ui:** show the memory total in the top bar ([f57b916](https://github.com/nednella/orchestrator/commit/f57b916aa26464368069ad0cabd56e796f08cce1))
* **ui:** show the terminals in the right panel, one tab for each group, for the whole project ([0e2133b](https://github.com/nednella/orchestrator/commit/0e2133b03aa3ca633da53e51090a05ca46905ff7))
* **ui:** show the thread's folder in a tip on the context card's device row ([fe82774](https://github.com/nednella/orchestrator/commit/fe827748984a11f01187a83f856c2280df3482a8))
* **ui:** show the wordmark as a splash when the app starts ([a490777](https://github.com/nednella/orchestrator/commit/a490777a1ead5b780a9efff89d04579a8982868f))
* **ui:** show toasts as a pile at the top middle of the window ([6bd813c](https://github.com/nednella/orchestrator/commit/6bd813cbcd16daef9969a73bafe9935f82077ba3))
* **ui:** split settings into sections with a side nav ([df83272](https://github.com/nednella/orchestrator/commit/df83272f671bd8296a489929bda6769e214d8ec4))
* **ui:** start a side chat with /side or /btw ([b7b205a](https://github.com/nednella/orchestrator/commit/b7b205a6f1fd8ae2589f66358d560cb106995460))
* **ui:** tick the worktree box when deleting a thread ([17aa899](https://github.com/nednella/orchestrator/commit/17aa89901f5c143cac98ed6dddfd6f1d3d5ceb7c))
* **ui:** toggle the panel from the issues and pull requests buttons ([79c50e3](https://github.com/nednella/orchestrator/commit/79c50e378d21e34acf18e46f4203b6bb7ba97991))
* **ui:** use neutral zinc tones for the default light theme's base colours ([c88ac3c](https://github.com/nednella/orchestrator/commit/c88ac3cc0a8f0535d5cefeaea699c12d2e601654))
* **ui:** widen the thread sidebar's least width to hold the title strip and six buttons ([e37e464](https://github.com/nednella/orchestrator/commit/e37e4645a3042267229f67297e9cb1ac8f1af1c4))
* **update:** read the running version's notes from its GitHub release ([649ba17](https://github.com/nednella/orchestrator/commit/649ba17c5e6834740997e8103067cfef791fc3ef))
* **usage:** draw each provider's limits as a block in its brand colour ([d4b8c9d](https://github.com/nednella/orchestrator/commit/d4b8c9db14fb5579d5b3add0c3ef9fe9c5a4ff2e))
* **usage:** key plan limits by provider ([990eeb3](https://github.com/nednella/orchestrator/commit/990eeb399a4cd8afc003f6b431339de48988abf6))


### Bug Fixes

* **browser:** stop the daemon of a thread with no window only when it runs ([45cde58](https://github.com/nednella/orchestrator/commit/45cde58a3c68c50155d1a44a4cd0c7c1bafc5f38))
* **browser:** stop the threads' agent-browser daemons when the app quits ([d0b3444](https://github.com/nednella/orchestrator/commit/d0b344474b1344012af1da57acc767c789052821))
* **chat:** hold a message with images behind the ones before it while a thread starts ([0c435c1](https://github.com/nednella/orchestrator/commit/0c435c1e53611f6e89103212ef635265ba30678a))
* **chat:** tell that a deleted thread waits on nothing, whatever its follower read ([a347531](https://github.com/nednella/orchestrator/commit/a34753131bec83d4afde64dea5bf19d9badf76e0))
* **chat:** wait for the followers when the app stops ([d6032d8](https://github.com/nednella/orchestrator/commit/d6032d8dfd14599af122af36d0e102f50ea119b0))
* **issues:** send the issues events in the order they are made ([1c88163](https://github.com/nednella/orchestrator/commit/1c88163c018882c2d9c92f110b30e71dd3d1d3da))
* **orchestration:** keep side chats out of the thread tools ([535d5ca](https://github.com/nednella/orchestrator/commit/535d5cacad64a9332d466c648612f33d923f1d1d))
* **orchestration:** refuse delegate from a side chat ([2d528a5](https://github.com/nednella/orchestrator/commit/2d528a5c6e93bb48a910ca8872f7491bd0b20fdc))
* **run:** keep a stray GIT_DIR from the commands the app runs ([4ce0c31](https://github.com/nednella/orchestrator/commit/4ce0c3106fd6d100365825284714f59c624375b7))
* **term:** keep a parent git's repo out of every pane ([a437ddf](https://github.com/nednella/orchestrator/commit/a437ddfa88db17a0060141d437371fe66222ec3c))
* **term:** read a tmux list again when a session line is cut short ([af97e5d](https://github.com/nednella/orchestrator/commit/af97e5d753425ea3f8f241dc0d1059f609d4b300))
* **threads:** do not wake a thread a delete runs for to give it what is held ([0d6f626](https://github.com/nednella/orchestrator/commit/0d6f62687ba08ced7a1c2836bf084ec3cd28df26))
* **threads:** drop git's entry for a start's worktree that is gone when the start is cancelled ([d48d47c](https://github.com/nednella/orchestrator/commit/d48d47c7beaa4a77fda69ba8f6b14808677be7e2))
* **threads:** end a start under the lock that finds no message held ([8e7e011](https://github.com/nednella/orchestrator/commit/8e7e011d5b0266c9dde0e999a86533569d661432))
* **threads:** exempt only a running set-up, and only from the delete checks ([b9c72a9](https://github.com/nednella/orchestrator/commit/b9c72a9e4f97dfd3b3d35f5e49e6e13da41d4317))
* **threads:** fetch into a repository one fetch at a time ([4a92fc4](https://github.com/nednella/orchestrator/commit/4a92fc40c2fb72decc6d09b74b9241b4df9ec115))
* **threads:** give the fetch for an issue branch its own time, apart from the look for the branch ([b9d4666](https://github.com/nednella/orchestrator/commit/b9d46660efe3b42cc3508f17b10a22f94584bbe3))
* **threads:** keep a browser taken over from an earlier run in the app's memory ([a948474](https://github.com/nednella/orchestrator/commit/a948474ccc25632fdc8876db3257954ee94a9e64))
* **threads:** keep a shell started while tmux was listed ([6a7315c](https://github.com/nednella/orchestrator/commit/6a7315cfa458f673e1b51e468852dc2b639664a2))
* **threads:** keep the worktree of a start that failed for its retry ([ab1bbe4](https://github.com/nednella/orchestrator/commit/ab1bbe4a3dcdcb0491a280d8b23502cf8e9e5ecc))
* **threads:** leave the worktree a start made when a delete without the box stops it ([82686b6](https://github.com/nednella/orchestrator/commit/82686b6a8e305824ffb0e85698658c245b4329f3))
* **threads:** let a delete that runs end before the app quits ([61ca86f](https://github.com/nednella/orchestrator/commit/61ca86f757b6586a144d3fde12010faba1b6e957))
* **threads:** let Stop end a start that waits for another start's worktree ([e0079eb](https://github.com/nednella/orchestrator/commit/e0079ebb20b2a9dcfce602df7e3ba08318c16196))
* **threads:** never fork an issue branch from a fetch that was stopped or timed out ([d53bb18](https://github.com/nednella/orchestrator/commit/d53bb180776b9cf3c0778ad4d2b03b557ef3acde))
* **threads:** never refuse a delete for the thread's own turn ([16d4464](https://github.com/nednella/orchestrator/commit/16d4464af600a18bda91416af1dbdd430ff5ba6a))
* **threads:** never run a stopped start in the project folder ([431e5b0](https://github.com/nednella/orchestrator/commit/431e5b01158ad6952833082a73f62f9e4b2835a1))
* **threads:** record a new worktree by its resolved path ([1b0bc6e](https://github.com/nednella/orchestrator/commit/1b0bc6ec7b0173a732cb888c1f30cb7ff9e6384e))
* **threads:** say a branch started from main as last fetched when origin cannot be reached ([2e211ba](https://github.com/nednella/orchestrator/commit/2e211ba68c5c138677d8ca31481d5efbb648247b))
* **threads:** send held messages to a running agent after a restart ([adc8c59](https://github.com/nednella/orchestrator/commit/adc8c5939987d15051f0dba7742d8d41345012f1))
* **threads:** send the first message once across a retry of the start ([7db3baa](https://github.com/nednella/orchestrator/commit/7db3baa40ef3a5c8116c9dbdac6a3d4706b99405))
* **threads:** show a restarted thread's real chat when its agent took the first message ([add8584](https://github.com/nednella/orchestrator/commit/add8584fdb6b42b6267237dcc6779fc06f4f807a))
* **threads:** show a set-up command that cannot start as failed ([cdb7f0d](https://github.com/nednella/orchestrator/commit/cdb7f0d5fba4f359ed8d6203fec42561bd7751e9))
* **threads:** start an issue after the delete of its thread has ended ([eb3e15e](https://github.com/nednella/orchestrator/commit/eb3e15ecc212bc4afce4f6a0b57ec32d9f390b0b))
* **threads:** start the set-up command after the agent ([9714900](https://github.com/nednella/orchestrator/commit/97149006e4cf645309894c4b9c9754a7d71525bd))
* **threads:** take a worktree a quit left unrecorded as the start's own on its retry ([915c5f9](https://github.com/nednella/orchestrator/commit/915c5f9fd50836fef0b8624b0018ec810d26271a))
* **threads:** take and remove only the worktree a start said it was making ([90d2cbf](https://github.com/nednella/orchestrator/commit/90d2cbfec49978c8c4adf56de23f86723da7060c))
* **threads:** take no worktree git did not finish, and forget one it failed to make ([73ddd9b](https://github.com/nednella/orchestrator/commit/73ddd9b31301a112d3a514523bed7f1a65d7717b))
* **threads:** tell a set-up terminal by a tmux tag, not by its name ([f196483](https://github.com/nednella/orchestrator/commit/f196483ed82d19bf3c2b66342df5e4fd27b7b83a))
* **threads:** tell Claude of a live access change with its next message ([17ff13e](https://github.com/nednella/orchestrator/commit/17ff13e1d6578156304047f7eefc26f1ab3017b8))
* **threads:** wait for a stopped thread's host before its worktree is checked ([592bbdf](https://github.com/nednella/orchestrator/commit/592bbdfa26895cbd1e22c6fe54ee7d1253f856cf))
* **threads:** wait for the host before the first held message ([5332709](https://github.com/nednella/orchestrator/commit/5332709e7c13474ec397990df0a9ad3ae8e0d6f3))
* **threads:** wait for the side chats a settle deletes ([294e091](https://github.com/nednella/orchestrator/commit/294e09162122f54490aad3225d82d61f42cbdd1e))
* **ui:** draw the thread card ring as a border, even on every side ([c306dce](https://github.com/nednella/orchestrator/commit/c306dce50aa59092b6f46af6e6b0e0644b89ff20))
* **ui:** drop everything kept of a thread once its delete is done ([760d6e3](https://github.com/nednella/orchestrator/commit/760d6e317a38f5a2cdb25e3461909fe295534f9c))
* **ui:** drop the file chip answer read least recently, and ask again when one goes ([f47e1ae](https://github.com/nednella/orchestrator/commit/f47e1ae3b9ba8aa14d32ebe8fd46176fdd952b44))
* **ui:** end the working timer of a start that failed or was cancelled ([cd13817](https://github.com/nednella/orchestrator/commit/cd13817eaa17ae563263761f80e5b9cf21f3c64a))
* **ui:** keep a cancelled start's Stop from holding the retry's Stop for ten seconds ([cb9017d](https://github.com/nednella/orchestrator/commit/cb9017dccdacb40aec27744f91d252281faa941e))
* **ui:** keep a refused thread's row and draft ([527916e](https://github.com/nednella/orchestrator/commit/527916e54e0b7631bab00ff5dd0984b4b67e9e60))
* **ui:** keep the chat's scroll bar at the right edge beside the context card ([4121def](https://github.com/nednella/orchestrator/commit/4121def07e82a4ae6853d2bd55e6b39cb49c96ad))
* **ui:** keep the thread sidebar's width to its rail and list ([51afb90](https://github.com/nednella/orchestrator/commit/51afb90d59d55628c3b78842fa461e7ded8e0938))
* **ui:** let a tall question preview scroll in its full-size dialog ([7693205](https://github.com/nednella/orchestrator/commit/7693205c0d8a72d122f2f0c33b918f800feccb30))
* **ui:** let no click reach the full-size html preview frame ([8fe01e1](https://github.com/nednella/orchestrator/commit/8fe01e13b18278920232b5f669fc8050cc00fd22))
* **ui:** make no chip of a path on the line a reply is still writing ([2a52f3c](https://github.com/nednella/orchestrator/commit/2a52f3c1d6a009404683dbb7c2793ceb71eb791d))
* **ui:** name news in the data folder setting ([77d5003](https://github.com/nednella/orchestrator/commit/77d5003724881db1b2203da8b8ce8edfcd899b5f))
* **ui:** open an outside chip by its real path, not by a path from the folder ([a1dfccb](https://github.com/nednella/orchestrator/commit/a1dfccbf21690502d540b7c1d671bd80127550b1))
* **ui:** raise soft and dim text to 4.5:1 contrast in Black and Light ([84cf517](https://github.com/nednella/orchestrator/commit/84cf51727fd09e477f054c2ed4fe962808e93b35))
* **ui:** say needs attention where the app says needs you ([914e2c3](https://github.com/nednella/orchestrator/commit/914e2c34c3aafd6d6d3e400f3d5e31314ccd6b2c))
* **ui:** say why a set-up command did not start and keep Send now off while a thread starts ([46ed2fd](https://github.com/nednella/orchestrator/commit/46ed2fd98247b21becfe6485a8b6e91a8aeeee0a))
* **ui:** set the saved theme before the first paint ([d4db4b8](https://github.com/nednella/orchestrator/commit/d4db4b877db77c325eda6b7dc5b205dcba7731e0))
* **ui:** set the thread sidebar's least width to the title strip ([0584f44](https://github.com/nednella/orchestrator/commit/0584f44f56880f09b6cba747a3df9e0f76131fb5))
* **ui:** show done actions in toasts as success and refusals as warnings ([f4e5d8d](https://github.com/nednella/orchestrator/commit/f4e5d8d4fad5df77bff6c2e1bff5f03ab321cb0d))
* **ui:** show one spinner on a working thread card ([fd1ee7d](https://github.com/nednella/orchestrator/commit/fd1ee7d06d517e5246d7f4638c71e64178861357))
* **ui:** show tooltips over overlays and dialogs ([dff8ddc](https://github.com/nednella/orchestrator/commit/dff8ddc91a765003f4677b9f37914e4c6470d800))
* **ui:** size the what's new dialog to its error line ([d582d12](https://github.com/nednella/orchestrator/commit/d582d1243a7c2309e0e618cb686b4ce6071462de))
* **ui:** use plain words in the clean-up toast ([c8f3deb](https://github.com/nednella/orchestrator/commit/c8f3deb73d655e64a777a11163693439a71069b3))
* **window:** open the window in the saved theme's colour ([ea61758](https://github.com/nednella/orchestrator/commit/ea61758abf52ef886699aeaae630ab9af528f4f4))


### Performance Improvements

* **chat:** find a log's last seq without decoding every line ([8b0d37b](https://github.com/nednella/orchestrator/commit/8b0d37b39ef728a9315bc247405c02eb097ebe3d))
* **chat:** skip decoding the events a read after a seq leaves out ([8d3bfff](https://github.com/nednella/orchestrator/commit/8d3bfffe50f5aa46c11ea70cf4fd7deee0ffe49b))
* **host:** read only the prompt events of the log at start ([62e8af5](https://github.com/nednella/orchestrator/commit/62e8af544cfa77753f0108fe31b5b73945296111))
* **threads:** stop sending each thread's history to the front end ([cb693dc](https://github.com/nednella/orchestrator/commit/cb693dc82c38b5720bf14823dabbefbe5c41b33a))
* **ui:** build only the running turn of a chat on a streamed delta ([b218af7](https://github.com/nednella/orchestrator/commit/b218af70125720f6e3ae2ce8292cd98bdc4a1bbc))

## Changelog
