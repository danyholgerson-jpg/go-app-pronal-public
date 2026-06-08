#!/bin/bash
# Fix email.go fallback templates for SendPostStatusUpdate
FILE="$1"

# 1. en bodyPlain - add imagesStatusList
sed -i '372s/\\n\\n— PronaAL", listingTitle, status, reason, listingURL)/\\n\\nImages:\\n%s\\n\\n— PronaAL", listingTitle, status, reason, listingURL, imagesStatusList)/' "$FILE"

# 2. en bodyHTML - add images_with_thumbs
sed -i '373s|<hr>|<div style='\''"'"'margin-top:16px;'"'"' '\''>{{images_with_thumbs}}</div><hr>|' "$FILE"

# 3. al bodyPlain
sed -i '377s/\\n\\n— PronaAL", listingTitle, status, reason, listingURL)/\\n\\nImazhet:\\n%s\\n\\n— PronaAL", listingTitle, status, reason, listingURL, imagesStatusList)/' "$FILE"

# 4. al bodyHTML - add images_with_thumbs
sed -i '378s|<hr>|<div style='\''"'"'margin-top:16px;'"'"' '\''>{{images_with_thumbs}}</div><hr>|' "$FILE"

# 5. it bodyPlain
sed -i '382s/\\n\\n— PronaAL", listingTitle, status, reason, listingURL)/\\n\\nImmagini:\\n%s\\n\\n— PronaAL", listingTitle, status, reason, listingURL, imagesStatusList)/' "$FILE"

# 6. it bodyHTML - add images_with_thumbs
sed -i '383s|<hr>|<div style='\''"'"'margin-top:16px;'"'"' '\''>{{images_with_thumbs}}</div><hr>|' "$FILE"

# 7. fallback send loop - expand return
sed -i '391s|\t\treturn s.sendEmailSMTP(to, fb.subject, fb.bodyPlain, fb.bodyHTML)|\t\tbodyHTML := fb.bodyHTML\n\t\tif imagesWithThumbs != "" {\n\t\t\tbodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)\n\t\t}\n\t\treturn s.sendEmailSMTP(to, fb.subject, fb.bodyPlain, bodyHTML)|' "$FILE"

echo "Done"
