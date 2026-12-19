<!-- placeholders: none -->

Read what a thread did. `thread` is its id. `view` is `messages` (what the user and the agent said, the default), `activity` (the tools it ran as well) or `media` (the images and text cards it showed the owner; open an image's `file` with Read). It returns the newest entries, in the order they happened. `before` is a sequence number, or with `media` an item's `at`: it returns the entries before it, so you can page back. `limit` is how many to return, 1 to 100 (default 20). A page cuts each text at 2,000 characters.
