#!/usr/bin/env bash
# Publishes the files in dist as the release of a version, of the commit given.
# The release is a draft, which only maintainers see, until all of its files have
# arrived. GitHub creates the tag when it is published. So a failure before that
# leaves no tag, and the next release gets the same version.
#
# Needs GH_TOKEN, allowed to write contents, and GH_REPO.
set -euo pipefail
version=$1 commit=$2 notes=$3
tag=v$version
cd "$(dirname "$0")/../dist"

fail() {
  echo "publish: $*" >&2
  exit 1
}

[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "$version isn't a version to release"
[[ $commit =~ ^[0-9a-f]{40}$ ]] || fail "$commit isn't a commit"
[ -s "$notes" ] || fail "there are no release notes"
sha256sum -c checksums.txt
if [ -n "$(gh api "repos/$GH_REPO/git/matching-refs/tags/$tag" --jq ".[] | select(.ref == \"refs/tags/$tag\") | .ref")" ]; then
  fail "$tag exists already"
fi

# drafts lists this workflow's drafts for the tag.
drafts() {
  gh api --paginate "repos/$GH_REPO/releases?per_page=100" \
    --jq ".[] | select(.draft and .tag_name == \"$tag\" and .author.login == \"github-actions[bot]\") | .id"
}

for id in $(drafts); do
  echo "Deleting draft $id, left by an attempt that failed"
  gh api -X DELETE "repos/$GH_REPO/releases/$id"
done

# GitHub answers 404 or 403 here if main has other workflow files than this
# commit by now. Then nothing is wrong: the release of the newer commit has this.
gh release create "$tag" --draft --target "$commit" --title "$tag" --notes-file "$notes" -- \
  Ticketer.dmg Ticketer-setup.exe ticketer-*.deb ticketer-*.rpm ticketer-*.tar.gz ticketer-*.zip spec.yaml checksums.txt

for _ in 1 2 3 4 5; do # the list can lag behind
  id=$(drafts)
  if [ -n "$id" ]; then break; fi
  sleep 3
done
[[ $id =~ ^[0-9]+$ ]] || fail "expected one draft for $tag, found: $id"
gh api "repos/$GH_REPO/releases/$id" --jq '.assets[] | select(.state == "uploaded") | "\(.digest)  \(.name)"' |
  LC_ALL=C sort > ../uploaded.txt
sha256sum -- * | sed 's/^/sha256:/' | LC_ALL=C sort | diff - ../uploaded.txt ||
  fail "the files on GitHub differ from these; the draft stays, unpublished"

gh api -X PATCH "repos/$GH_REPO/releases/$id" -F draft=false -f make_latest=true --jq '"Published " + .html_url'
