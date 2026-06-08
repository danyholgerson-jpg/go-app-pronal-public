"""Add sendPostStatusUpdateEmail call in the else branch of AskReview"""
import sys

with open(sys.argv[1], 'r') as f:
    content = f.read()

# Pattern: after the dbErr return check in the else branch, add the call
old = '\t\t\t\treturn\n\t\t\t}\n\n\t\t\tjson.NewEncoder(w).Encode(map[string]string{\n\t\t\t\t"status":     "success",\n\t\t\t\t"message":    "Postimi u aktivua.'
new = '\t\t\t\treturn\n\t\t\t}\n\t\t\th.sendPostStatusUpdateEmail(db, id, "active", "")\n\n\t\t\tjson.NewEncoder(w).Encode(map[string]string{\n\t\t\t\t"status":     "success",\n\t\t\t\t"message":    "Postimi u aktivua.'

if old in content:
    content = content.replace(old, new, 1)
    print("OK - added call in else branch")
else:
    print("FAIL - pattern not found")
    # Debug - find the context
    idx = content.find('sendPostStatusUpdateEmail')
    if idx >= 0:
        print(f"First call already added at position {idx}")
    else:
        print("sendPostStatusUpdateEmail not found anywhere")

with open(sys.argv[1], 'w') as f:
    f.write(content)
print("Done")
