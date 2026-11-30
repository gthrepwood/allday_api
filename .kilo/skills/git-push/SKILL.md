---
name: git-push
description: Commit all changes and push to the remote repository. Use when you want to save your work to git.
---

# Skill: Git Push

This skill commits all staged and unstaged changes to git and pushes them to the remote repository.

## When to use

- After making code changes that should be saved
- Before ending a session to persist work
- When the user asks to commit and push

## How it works

1. Stages all changes (including new files and deletions) with git add -A
2. Commits with a descriptive message
3. Pushes to the remote main branch

## Example invocation

User: git commit and push
Agent: Uses this skill to run git add -A, git commit, and git push.

## Safety

- Only operates within the current repository
- Does not force-push
- Shows git status before committing so the user can review what will be committed
